package main

// Фаза -p34-phases t14 — сценарий T-14 плана 3.4 через бакенд на стенде: режим «Обслуживание»
// выключает правило — событие охраны его не запускает, ручной runRule запускает; режим снят —
// событие снова запускает. Бакенды поднимает scripts/accept-stand.sh, проба идёт в STAND_CMD:
//
//	STAND_CMD='go run ./tests/stand/probe -p34 -p34-raw -p34-phases t14' scripts/accept-stand.sh
//
// ЗАПИСЬ: сброс стенда бакендом (POST /test/reset) в начале и в конце, правило «probe-p34-t14»
// создаётся бакендом и уходит со сбросом; охрана камеры с identifier 1 ставится и снимается.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
)

// p34Backend, p34Backend2 — экземпляры A и B бакенда на стенде (флаги -p34-backend, -p34-backend2).
var p34Backend, p34Backend2 string

const p34ModeService = "f0000001-0003-4000-8000-000000000000" // «Обслуживание» набора one-domain, off.all

var p34HTTP = &http.Client{Timeout: 120 * time.Second}

func (p *p34Probe) http(method, base, path string, body any) (int, []byte) {
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, base+path, r)
	if err != nil {
		p.say("%s %s: %v", method, path, err)
		return 0, nil
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	start := time.Now()
	resp, err := p34HTTP.Do(req)
	if err != nil {
		p.say("%s %s: %v", method, path, err)
		return 0, nil
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	p.say("%s %s%s → %d за %d мс", method, base, path, resp.StatusCode, time.Since(start).Milliseconds())
	return resp.StatusCode, out
}

// t14Starts — различные запуски макроса id с момента since: всего и по ручному инициатору.
func (p *p34Probe) t14Starts(since time.Time, id string) (all, manual int) {
	p.mu2.Lock()
	defer p.mu2.Unlock()
	seen := map[string]bool{}
	for _, e := range p.ev {
		if e.at.Before(since) || e.kind != "macro" || !e.started || e.id != id || seen[e.evGUID] {
			continue
		}
		seen[e.evGUID] = true
		all++
		if containsAny(e.text, "MIT_MANUAL", "MIT_USER") {
			manual++
		}
	}
	return all, manual
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if bytes.Contains([]byte(s), []byte(sub)) {
			return true
		}
	}
	return false
}

// t14Arm снимает и ставит охрану камеры и ждёт обработку события.
func (p *p34Probe) t14Arm(cam string) time.Time {
	p.arm(cam, false)
	time.Sleep(time.Second)
	at := time.Now()
	p.arm(cam, true)
	time.Sleep(3 * time.Second)
	return at
}

func (p *p34Probe) t14() {
	a, b := p34Backend, p34Backend2
	reset := map[string]any{"fixture": "one-domain", "freezeClock": false}
	if code, out := p.http(http.MethodPost, a, "/test/reset", reset); code != http.StatusOK {
		p.say("сброс стенда: %d %s", code, out)
		return
	}
	defer func() {
		p.disarmAll()
		p.http(http.MethodPost, a, "/test/reset", reset)
	}()

	// Камера с identifier 1 и правило-образец набора.
	code, out := p.http(http.MethodGet, a, "/units?"+url.Values{"kind": {"camera"}}.Encode(), nil)
	var units struct {
		Items []struct {
			UID        string         `json:"uid"`
			Name       string         `json:"name"`
			Properties map[string]any `json:"properties"`
		} `json:"items"`
	}
	if code != http.StatusOK || json.Unmarshal(out, &units) != nil {
		p.say("список камер: %d %.300s", code, out)
		return
	}
	camUID := ""
	for _, u := range units.Items {
		if fmt.Sprint(u.Properties["identifier"]) == "1" {
			camUID = u.UID
			p.say("камера %s «%s»", u.UID, u.Name)
		}
	}
	if camUID == "" {
		p.say("камеры с identifier 1 нет")
		return
	}
	code, out = p.http(http.MethodGet, a, "/rules/70000001-0000-4000-8000-000000000000", nil)
	var rule map[string]any
	if code != http.StatusOK || json.Unmarshal(out, &rule) != nil {
		p.say("правило-образец: %d %.300s", code, out)
		return
	}
	body := map[string]any{}
	for _, k := range []string{"name", "enabled", "logOnly", "logOnlySince", "start", "runMode", "operatorMenu",
		"ratePerMinute", "windowSec", "runAt", "repeat", "triggers", "conditions", "steps", "owner", "purpose",
		"serverId", "runAsRoleId", "allowChain"} {
		body[k] = rule[k]
	}
	target := map[string]any{"include": []any{map[string]any{"uid": camUID}}, "exclude": []any{}, "gone": []any{}, "fromEvent": false}
	body["name"] = p34Prefix + "t14"
	body["start"], body["runMode"], body["conditions"] = "event", "always", []any{}
	body["triggers"] = []any{map[string]any{"source": "unit", "kinds": []any{"camera"}, "event": "arm.on", "target": target, "match": map[string]any{}}}
	code, out = p.http(http.MethodPost, a, "/rules", body)
	var made struct {
		ID string `json:"id"`
	}
	if code != http.StatusCreated || json.Unmarshal(out, &made) != nil {
		p.say("createRule: %d %.500s", code, out)
		return
	}
	macro := p.get(made.ID)
	if macro == nil {
		p.say("макроса правила %s в NGP нет", made.ID)
		return
	}
	raw, _ := protojson.Marshal(macro)
	p.say("макрос правила: %.600s", raw)
	cam := ""
	for _, c := range macro.GetConditions() {
		if arm := c.GetArm(); arm != nil {
			cam = arm.GetZone()
		}
	}
	gate := macro.GetMode().GetTimeZone().GetTimezoneId()
	if cam == "" || gate == "" {
		p.say("у макроса нет условия охраны (%q) или затвора time_zone (%q)", cam, gate)
		return
	}

	verdict := true
	check := func(label string, ok bool, format string, args ...any) {
		mark := "OK"
		if !ok {
			mark, verdict = "НЕТ", false
		}
		p.say("%s: %s — %s", label, mark, fmt.Sprintf(format, args...))
	}

	at := p.t14Arm(cam)
	n, _ := p.t14Starts(at, made.ID)
	check("1. затвор открыт, событие охраны", n == 1, "запусков %d, ждали 1", n)

	code, out = p.http(http.MethodPost, b, "/modes/current", map[string]any{"modeId": p34ModeService})
	check("2. B: режим «Обслуживание»", code == http.StatusOK, "%d %.200s", code, out)
	_, out = p.http(http.MethodGet, a, "/rules/"+made.ID, nil)
	var st struct {
		Status map[string]any `json:"status"`
	}
	_ = json.Unmarshal(out, &st)
	check("3. A: статус правила", st.Status["state"] == "off", "status %v", st.Status)
	at = p.t14Arm(cam)
	n, _ = p.t14Starts(at, made.ID)
	check("4. затвор закрыт, событие охраны", n == 0, "запусков %d, ждали 0", n)

	at = time.Now()
	code, out = p.http(http.MethodPost, a, "/rules/"+made.ID+"/run", map[string]any{"idempotencyKey": "probe-p34-t14-" + p.tag})
	time.Sleep(3 * time.Second)
	n, _ = p.t14Starts(at, made.ID)
	check("5. A: ручной runRule в режиме", code == http.StatusCreated && n == 1, "%d, запусков %d, ждали 201 и 1", code, n)

	code, out = p.http(http.MethodPost, a, "/modes/current", map[string]any{"modeId": nil})
	check("6. A: режим снят", code == http.StatusOK, "%d %.200s", code, out)
	at = p.t14Arm(cam)
	n, _ = p.t14Starts(at, made.ID)
	check("7. затвор открыт снова, событие охраны", n == 1, "запусков %d, ждали 1", n)

	p.show(p.t0, "macro", made.ID)
	result := "ДА"
	if !verdict {
		result = "НЕТ"
	}
	p.say("ИТОГ T-14 на стенде: режим выключает правило для события, ручной запуск проходит, снятие режима возвращает запуск — %s", result)
}
