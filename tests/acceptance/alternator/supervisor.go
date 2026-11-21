package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

type supervisor struct {
	command []string
	baseURL string
	mu      sync.Mutex
	process *exec.Cmd
	done    chan struct{}
	paused  bool
}

func startSupervisor(command, baseURL string) (*supervisor, error) {
	parts, err := splitCommand(command)
	if err != nil {
		return nil, err
	}
	s := &supervisor{command: parts, baseURL: baseURL}
	s.mu.Lock()
	err = s.startLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if err := s.waitHealthy(); err != nil {
		_ = s.stop()
		return nil, err
	}
	return s, nil
}

func (s *supervisor) startLocked() error {
	if len(s.command) == 0 {
		return fmt.Errorf("пустая команда B")
	}
	command := exec.Command(s.command[0], s.command[1:]...)
	command.Env = os.Environ()
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		return err
	}
	s.process = command
	s.done = make(chan struct{})
	done := s.done
	go func() {
		_ = command.Wait()
		close(done)
	}()
	return nil
}

func (s *supervisor) restart() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.terminateLocked(); err != nil {
		return err
	}
	if err := s.startLocked(); err != nil {
		return err
	}
	return s.waitHealthy()
}

func (s *supervisor) stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.terminateLocked()
}

func (s *supervisor) start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.process != nil {
		return nil
	}
	if err := s.startLocked(); err != nil {
		return err
	}
	return s.waitHealthy()
}

func (s *supervisor) pause() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.process == nil {
		return fmt.Errorf("B не запущен")
	}
	if s.paused {
		return nil
	}
	if err := s.process.Process.Signal(syscall.SIGSTOP); err != nil {
		return err
	}
	s.paused = true
	return nil
}

func (s *supervisor) resume() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.process == nil || !s.paused {
		return nil
	}
	if err := s.process.Process.Signal(syscall.SIGCONT); err != nil {
		return err
	}
	s.paused = false
	return nil
}

func (s *supervisor) terminateLocked() error {
	if s.process == nil {
		return nil
	}
	process := s.process
	done := s.done
	paused := s.paused
	s.process = nil
	s.done = nil
	s.paused = false
	if paused {
		_ = process.Process.Signal(syscall.SIGCONT)
	}
	err := process.Process.Signal(syscall.SIGTERM)
	if errors.Is(err, os.ErrProcessDone) {
		err = nil
	}
	select {
	case <-done:
		return err
	case <-time.After(5 * time.Second):
		if killErr := process.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			err = errors.Join(err, killErr)
		}
		<-done
		return err
	}
}

func (s *supervisor) waitHealthy() error {
	client := &http.Client{Timeout: 200 * time.Millisecond}
	// /ready, а не /health: до построения общего индекса чтения отвечают 503 (план «Большой домен», 3.6).
	url := strings.TrimRight(s.baseURL, "/") + "/ready"
	deadline := time.Now().Add(10 * time.Second)
	var lastErr error
	for {
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("ready вернул %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("B не стал готов за 10 с: %w", lastErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func splitCommand(command string) ([]string, error) {
	var args []string
	var current strings.Builder
	var quote rune
	escaped := false
	started := false
	for _, char := range command {
		if escaped {
			current.WriteRune(char)
			escaped = false
			started = true
			continue
		}
		if char == '\\' && quote != '\'' {
			escaped = true
			started = true
			continue
		}
		if quote != 0 {
			if char == quote {
				quote = 0
			} else {
				current.WriteRune(char)
			}
			started = true
			continue
		}
		switch char {
		case '\'', '"':
			quote = char
			started = true
		case ' ', '\t', '\r', '\n':
			if started {
				args = append(args, current.String())
				current.Reset()
				started = false
			}
		default:
			current.WriteRune(char)
			started = true
		}
	}
	if escaped || quote != 0 {
		return nil, fmt.Errorf("незавершённая кавычка или экранирование в команде B")
	}
	if started {
		args = append(args, current.String())
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("пустая команда B")
	}
	return args, nil
}
