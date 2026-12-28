package skills

import (
	"strings"
	"testing"
)

func TestSet(t *testing.T) {
	got := Set(`D:\DJ's tools`)
	if !strings.HasPrefix(got, "---\nname: "+SetName+"\n") {
		t.Errorf("the skill starts with %q", got[:40])
	}
	if strings.Count(got, "\n"+`'D:\DJ''s tools', `+firstPlace+", ") != 1 {
		t.Error("the folder of the program is not in the skill")
	}
}
