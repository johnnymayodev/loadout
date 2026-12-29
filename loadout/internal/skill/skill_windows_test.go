package skill

import "testing"

func TestWindowsValidateNameRejectsDevices(t *testing.T) {
	for _, name := range []string{"NUL", "con", "COM1", "why:stream", "C:"} {
		if ValidateName(name) == nil {
			t.Errorf("ValidateName(%q) = nil, want an error", name)
		}
	}
}
