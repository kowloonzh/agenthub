package command

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		in   string
		want Action
	}{
		{"", Ignore},
		{"   ", Ignore},
		{"\t\n", Ignore},
		{"/exit", Exit},
		{"  /exit  ", Exit},
		{"/exit\n", Exit},
		{"/agents", Broadcast},
		{"  /agents  ", Broadcast},
		{"/agents anything", Broadcast},
		{"/unknown", Broadcast},
		{"/exit now", Broadcast},
		{"hello", Broadcast},
	}
	for _, tc := range cases {
		if got := Classify(tc.in); got != tc.want {
			t.Errorf("Classify(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// OpenAgents must not exist: /agents is an ordinary broadcast now.
func TestNoOpenAgentsAction(t *testing.T) {
	if Classify("/agents") != Broadcast {
		t.Fatal("/agents must be a plain broadcast")
	}
}
