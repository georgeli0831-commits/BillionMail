package sourcingweb

import "testing"

func TestRobotsRules(t *testing.T) {
	raw := []byte(`User-agent: *
Disallow: /
User-agent: OkwhipSourcingBot
Disallow: /private
Allow: /private/public
Disallow: /files/*.pdf$
Disallow: /same
Allow: /same
Disallow: /foo/%62%61%7A
Disallow: /encoded%2Fpart
Disallow: /café
Disallow: /literal%2A
User-agent: OKWHIPSOURCINGBOT
Disallow: /other
`)
	rules, err := parseRobots(raw)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"/": true, "/private": false, "/private/public/menu": true, "/files/a.pdf": false, "/files/a.pdf?x=1": true,
		"/same": true, "/other": false, "/foo/baz": false, "/foo/%62az": false, "/encoded%2fpart": false,
		"/encoded/part": true, "/caf%C3%A9": false, "/literal%2A": false, "/literalXYZ": true, "/robots.txt": true,
	} {
		if got := robotsAllow(rules, path); got != want {
			t.Errorf("%s got%v want%v", path, got, want)
		}
	}
}

func TestRobotsFallbackAndEmptySpecificGroup(t *testing.T) {
	for _, test := range []struct {
		body    string
		allowed bool
	}{
		{"User-agent: *\nDisallow: /\n", false},
		{"User-agent: OtherBot\nDisallow: /\n", true},
		{"User-agent: *\nDisallow: /\nUser-agent: OkwhipSourcingBot\n", true},
		{"Disallow: /\n", true},
		{"User-agent: *\nDisallow:\n", true},
		{"User-agent: *\nDisallow: /private\nSitemap: x\nAllow: /private/public\n", false},
	} {
		rules, err := parseRobots([]byte(test.body))
		if err != nil {
			t.Fatal(err)
		}
		path := "/private"
		if robotsAllow(rules, path) != test.allowed {
			t.Errorf("body %q", test.body)
		}
	}
}
