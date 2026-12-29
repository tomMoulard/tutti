package core

import "testing"

func TestDeviceName(t *testing.T) {
	t.Parallel()
	const apple = " AppleWebKit/605.1.15 (KHTML, like Gecko)"
	for in, want := range map[string]string{
		"":                         "",
		"connect-go/1.19 (go1.26)": "A program",
		"wget (Linux)":             "A program on Linux",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0":                                    "Firefox on Windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140": "Edge on Windows",
		"Mozilla/5.0 (Linux; Android 16; Pixel 9; wv) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537":  "Tutti app on Android",
		"Mozilla/5.0 (Linux; Android 16; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36":         "Chrome on Android",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)" + apple:                                                             "Tutti app on Mac",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)" + apple + " Version/26.0 Safari/605.1.15":                           "Safari on Mac",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)" + apple + " CriOS/140.0 Mobile/15E148 Safari/604.1":          "Chrome on iPhone",
	} {
		if got := DeviceName(in); got != want {
			t.Errorf("DeviceName(%q) = %q, want %q", in, got, want)
		}
	}
}
