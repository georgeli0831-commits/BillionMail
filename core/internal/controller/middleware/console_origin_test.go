package middleware

import "testing"

func productionPolicy(t *testing.T) OriginPolicy {
	t.Helper()
	t.Setenv(DeployProfileEnv, ProductionProfile)
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", "https://console.example.com")
	trusted, err := ParseTrustedProxies("172.29.252.14,fd2a:7c19:37::14")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewOriginPolicy(trusted)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestOriginPolicyProduction(t *testing.T) {
	p := productionPolicy(t)
	connector, connector6 := "172.29.252.14:40000", "[fd2a:7c19:37::14]:40000"
	allowed := []struct{ host, origin, remote string }{
		{"console.example.com", "", connector},
		{"console.example.com", "https://console.example.com", connector},
		{"console.example.com:443", "https://console.example.com", connector6},
		{"127.0.0.1:80", "", "127.0.0.1:50000"},
	}
	for _, c := range allowed {
		if !p.Allowed(c.host, c.origin, c.remote) {
			t.Fatalf("expected allowed: %+v", c)
		}
	}
	refused := []struct{ host, origin, remote string }{
		{"console.example.com", "http://console.example.com", connector},
		{"console.example.com", "https://evil.example.org", connector},
		{"console.example.com", "https://console.example.com:8443", connector},
		{"console.example.com", "null", connector},
		{"other.example.com", "", connector},
		{"console.example.com.evil.org", "", connector},
		{"127.0.0.1:4361", "http://127.0.0.1:4361", connector},
		{"console.example.com", "", "172.29.252.13:40000"},
		{"console.example.com", "", "198.51.100.7:40000"},
		{"console.example.com", "", "127.0.0.1:50000"},
		{"127.0.0.1:80", "http://127.0.0.1:80", "127.0.0.1:50000"},
		{"127.0.0.1:80", "", connector},
		{"console.example.com", "", "garbage"},
	}
	for _, c := range refused {
		if p.Allowed(c.host, c.origin, c.remote) {
			t.Fatalf("expected refused: %+v", c)
		}
	}
}

func TestOriginPolicyLocalUnchanged(t *testing.T) {
	t.Setenv(DeployProfileEnv, "")
	t.Setenv("BILLIONMAIL_LOCAL_UI_PORT", "4361")
	p, err := NewOriginPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Allowed("127.0.0.1:4361", "http://127.0.0.1:4361", "172.29.253.13:1") {
		t.Fatal("local loopback UI must keep working")
	}
	// Without the explicit production profile the public host stays refused,
	// even from a configured connector address.
	trusted, _ := ParseTrustedProxies("172.29.252.14")
	p, _ = NewOriginPolicy(trusted)
	if p.Allowed("console.example.com", "https://console.example.com", "172.29.252.14:1") {
		t.Fatal("public host must need the explicit production profile")
	}
}

func TestOriginPolicyRefusesPartialProduction(t *testing.T) {
	trusted, _ := ParseTrustedProxies("172.29.252.14")
	for _, c := range []struct {
		profile, url string
		trusted      bool
	}{
		{"production", "https://console.example.com", true},
		{ProductionProfile, "https://console.example.com", false},
		{ProductionProfile, "http://console.example.com", true},
		{ProductionProfile, "https://console.example.com:8443", true},
		{ProductionProfile, "https://console.example.com/x", true},
		{ProductionProfile, "https://Console.example.com", true},
		{ProductionProfile, "https://203.0.113.5", true},
		{ProductionProfile, "", true},
	} {
		t.Setenv(DeployProfileEnv, c.profile)
		t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", c.url)
		set := trusted
		if !c.trusted {
			set = nil
		}
		if _, err := NewOriginPolicy(set); err == nil {
			t.Fatalf("expected startup refusal: %+v", c)
		}
	}
}
