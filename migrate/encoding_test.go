package migrate

import "testing"

func TestMojibake(t *testing.T) {
	for in, want := range map[string]string{
		"Itâ€™s broken":   "â€™",
		"CafÃ©":           "Ã©",
		"priceÂ here":     "Â ",
		"It’s fine, café": "",
		"p\u00e5\u00a0\u00a0trafik, \u00c9\u00a0x": "",
		"SÃO PAULO, naïve, Été":                    "",
	} {
		if got := mojibakeSample(in); got != want {
			t.Errorf("mojibakeSample(%q) = %q, want %q", in, got, want)
		}
	}
}
