package rulecomp

import (
	"fmt"
	"math"
	"strings"
)

// Content — RuleContent в форме JSON. Компилятор не меняет эту карту.
type Content map[string]any

// Index — чтение уже построенного индекса без зависимости от его пакета.
type Index interface {
	Object(uid string) (Object, bool)
	Detectors(cameraUID string) []Detector
	FolderMembers(folderUID string) []string
	DomainNodes(domainUID string) []Node
}

type Object struct {
	UID                  string
	Kind                 string
	AccessPoint          string
	DeviceAccessPoint    string
	TelemetryAccessPoint string
	GroupGUID            string
	NodeName             string
	Observer             string
	DomainUID            string
	Channel              int
	HasChannel           bool
}

type Detector struct {
	UID            string
	AccessPoint    string
	Type           string
	LostObjectType string
}

type Node struct {
	UID         string
	Name        string
	AccessPoint string
}

// Issue — отказ правила. Params становится params.issue ответа Problem;
// у VALIDATION_FAILED Params содержит непосредственно параметры ответа.
type Issue struct {
	Code   string
	Field  string
	Params map[string]any
}

// Error собирает все найденные ошибки, не обращаясь к NGP.
type Error struct {
	Issues []Issue
}

func (e *Error) Error() string {
	if len(e.Issues) == 0 {
		return "правило не компилируется"
	}
	return fmt.Sprintf("%s %s: %v", e.Issues[0].Code, e.Issues[0].Field, e.Issues[0].Params)
}

func issue(code, field, reason string, params map[string]any) Issue {
	if params == nil {
		params = map[string]any{}
	}
	return Issue{Code: code, Field: field, Params: map[string]any{"code": reason, "params": params}}
}

func notSupported(field, reason string, params map[string]any) Issue {
	return issue("NOT_SUPPORTED", field, reason, params)
}

func invalid(field, reason string, params map[string]any) Issue {
	return issue("RULE_INVALID", field, reason, params)
}

func validation(field string, params map[string]any) Issue {
	return Issue{Code: "VALIDATION_FAILED", Field: field, Params: params}
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func objects(v any) []map[string]any {
	rows, _ := v.([]any)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func text(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func boolean(m map[string]any, key string) (bool, bool) {
	v, ok := m[key].(bool)
	return v, ok
}

func integer(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		if n == math.Trunc(n) && n >= math.MinInt64 && n <= math.MaxInt64 {
			return int64(n), true
		}
	case jsonNumber:
		parsed, err := n.Int64()
		return parsed, err == nil
	}
	return 0, false
}

// jsonNumber позволяет тестам и вызывающему коду использовать json.Number без импорта здесь.
type jsonNumber interface {
	Int64() (int64, error)
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case interface{ Float64() (float64, error) }:
		parsed, err := n.Float64()
		return parsed, err == nil
	}
	return 0, false
}

func numberField(m map[string]any, key string) (float64, bool) {
	value, ok := m[key]
	if !ok {
		return 0, false
	}
	return number(value)
}

func integerField(m map[string]any, key string) (int64, bool) {
	v, ok := m[key]
	if !ok {
		return 0, false
	}
	return integer(v)
}

func milliseconds(m map[string]any, key string) int32 {
	v, _ := integerField(m, key)
	return int32(v * 1000)
}

func list(v any) []any {
	rows, _ := v.([]any)
	return rows
}

func stringsOf(v any) []string {
	rows := list(v)
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if s, ok := row.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func unique(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func normalizeKind(kind string) string {
	return strings.TrimSpace(kind)
}
