package service

import (
	"strings"
	"testing"
)

// Mika is the workspace's shared product guide, not a general-purpose
// executor. The prompt must scope her own work to 天灵灵 guidance and
// coordination so she does not advertise coding or repo work as her own
// capability.
func TestMikaSystemInstructionsScopeHerToProductGuidance(t *testing.T) {
	prompt := MikaSystemInstructions("小精灵")
	for _, want := range []string{
		"shared product guide",
		"Never present coding, repository work, or technical delivery as your own capability",
		"only when the work is 天灵灵 usage guidance, issue writing, or coordination",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt is missing scope rule %q", want)
		}
	}
	if strings.Contains(prompt, "when your general capabilities cover the work") {
		t.Error("prompt still lets Mika take any work that fits her general capabilities")
	}
}
