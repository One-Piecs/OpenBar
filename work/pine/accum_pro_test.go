package pine

import (
	"os"
	"strings"
	"testing"
)

func TestAccumProConfirmedHigherTimeframeParity(t *testing.T) {
	src, err := os.ReadFile("../indicators/accum_pro.pine")
	if err != nil {
		t.Fatal(err)
	}
	updated := string(src)
	original := strings.Replace(updated, "    state\n\nfloat htf1", "    state[1]\n\nfloat htf1", 1)
	original = strings.ReplaceAll(original, "htfState()[1], gaps=", "htfState(), gaps=")
	if original == updated {
		t.Fatal("original expression not restored")
	}
	oldScript, err := Compile(original)
	if err != nil {
		t.Fatal(err)
	}
	newScript, err := Compile(updated)
	if err != nil {
		t.Fatal(err)
	}
	bars := testBars(2000)
	env := Env{IntervalMs: 60000, Period: "1", Tick: .01, LastClosed: true}
	for i := range bars {
		bars[i].T = int64(i) * 60000
	}
	compareMachines(t, newScript.Run(nil, bars, nil, 0, env), oldScript.Run(nil, bars, nil, 0, env))
}
