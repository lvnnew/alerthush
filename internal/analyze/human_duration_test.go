package analyze

import "testing"
import "time"

func TestHumanDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{13*24*time.Hour + 12*time.Hour, "13d 12h"},
		{2*time.Hour + 5*time.Minute, "2h 5m"},
		{45 * time.Minute, "45m"},
		{30 * time.Second, "30s"},
		{0, "0s"},
	}
	for _, c := range cases {
		if got := HumanDuration(c.d); got != c.want {
			t.Fatalf("%v: got %q want %q", c.d, got, c.want)
		}
	}
}

func TestPlural(t *testing.T) {
	if Plural(1, "episode", "episodes") != "episode" {
		t.Fatal()
	}
	if Plural(2, "episode", "episodes") != "episodes" {
		t.Fatal()
	}
}
