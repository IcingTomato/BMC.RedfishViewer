package hostparse

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseHyphenatedHostnames(t *testing.T) {
	hosts, err := Parse("bmc-node-01.lab, bmc-rack-a-02.internal, BMC-NODE-01.LAB")
	if err != nil {
		t.Fatalf("expected hyphenated hostnames to parse cleanly, got error: %v", err)
	}
	if len(hosts) != 2 {
		t.Fatalf("expected 2 deduplicated hosts, got %d: %v", len(hosts), hosts)
	}
	if hosts[0] != "bmc-node-01.lab" || hosts[1] != "bmc-rack-a-02.internal" {
		t.Fatalf("unexpected hosts: %v", hosts)
	}
}

func TestParseRangesAndCIDR(t *testing.T) {
	hosts, err := Parse("10.1.6.131-133")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(hosts) != 3 || hosts[0] != "10.1.6.131" || hosts[2] != "10.1.6.133" {
		t.Fatalf("unexpected range expansion: %v", hosts)
	}

	cidr, err := Parse("10.1.7.0/30")
	if err != nil {
		t.Fatalf("unexpected CIDR error: %v", err)
	}
	if len(cidr) != 2 || cidr[0] != "10.1.7.1" || cidr[1] != "10.1.7.2" {
		t.Fatalf("unexpected /30 expansion: %v", cidr)
	}

	v6, err := Parse("[2001:db8::1]-2001:db8::3")
	if err != nil {
		t.Fatalf("unexpected IPv6 range error: %v", err)
	}
	if len(v6) != 3 {
		t.Fatalf("expected 3 IPv6 hosts, got %d: %v", len(v6), v6)
	}
}

func TestParseRejectsInvalid(t *testing.T) {
	for _, bad := range []string{"", "https://10.0.0.1", "10.0.0.1:443", "10.0.0.0/8", "10.0.0.10-5"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("expected error for %q, got nil", bad)
		}
	}
}

func TestReadCredentialsWithHostnamesAndFormats(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "creds.txt")
	content := `# comment
ip,user,password
bmc-node-01.lab,admin,"pass,word"
10.1.6.10	root	secret123
10.1.6.11 ops mypass
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	recs, order, err := ReadCredentials(path)
	if err != nil {
		t.Fatalf("ReadCredentials failed: %v", err)
	}
	if len(order) != 3 {
		t.Fatalf("expected 3 records, got %d", len(order))
	}
	if recs["bmc-node-01.lab"].Password != "pass,word" {
		t.Fatalf("unexpected CSV quoted password: %+v", recs["bmc-node-01.lab"])
	}
	if recs["10.1.6.10"].UserName != "root" || recs["10.1.6.10"].Password != "secret123" {
		t.Fatalf("unexpected tab record: %+v", recs["10.1.6.10"])
	}
	if recs["10.1.6.11"].UserName != "ops" || recs["10.1.6.11"].Password != "mypass" {
		t.Fatalf("unexpected space record: %+v", recs["10.1.6.11"])
	}
}

func TestReadCredentialsConflict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.txt")
	content := "bmc-a.lab admin pass1\nbmc-a.lab admin pass2\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadCredentials(path); err == nil {
		t.Fatal("expected conflict error, got nil")
	}
}
