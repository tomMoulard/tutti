package core

import "testing"

func TestCSSLoads(t *testing.T) {
	t.Parallel()
	for css, want := range map[string]string{
		"": "",
		"body { font-size: 18px; background: linear-gradient(red, blue) }":    "",
		"a { background: URL(https://example.com/x) }":                        "url(",
		`a[value^="a"] { background: image-set("https://example.com/a" 1x) }`: "image-set(",
		`a { background: -webkit-image-set("https://example.com/a" 1x) }`:     "image-set(",
		`@import "https://example.com/x.css";`:                                "@import",
		`a { background: u\72l(https://example.com/x) }`:                      `\`,
		"@font-face { src: src(\"https://example.com/x\") }":                  "src(",
	} {
		if got := CSSLoads(css); got != want {
			t.Errorf("%s: got %q, want %q", css, got, want)
		}
	}
}
