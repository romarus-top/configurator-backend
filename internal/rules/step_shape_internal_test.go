package rules

import (
	"testing"
)

// Шаг check или команда объекта с source — не действие системы: 422 VALIDATION_FAILED и у выключенного
// правила (../consolem/tests/api-automation.js:189-191).
func TestStepWithSourceOutsideSystemActionIsInvalid(t *testing.T) {
	for name, step := range map[string]map[string]any{
		"check":      {"control": "check", "what": "online", "source": "ntf", "action": "sms"},
		"unitAction": {"type": "unitAction", "action": "record", "target": nil, "params": map[string]any{}, "source": "ntf"},
	} {
		if err := validateStepTypes([]any{step}); err == nil {
			t.Fatalf("%s: шаг с source принят", name)
		}
	}
	if err := validateStepTypes([]any{map[string]any{"source": "ntf", "action": "sms", "phone": "1"}}); err != nil {
		t.Fatalf("действие системы отклонено: %v", err)
	}
}
