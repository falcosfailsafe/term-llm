package providerhealth

import "testing"

func TestUnencryptedUpstream(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": false, "127.0.0.1": false, "::1": false, "::ffff:127.0.0.1": false,
		"10.1.2.3": false, "172.16.0.1": false, "192.168.1.20": false, "::ffff:192.168.1.20": false,
		"169.254.1.1": false, "fe80::1%eth0": false, "fd12::1": false, "100.101.102.103": false,
		"strata": false, "Strata.LOCAL.": false, "gpu.lan": false, "gpu.tail1234.ts.net": false,
		"8.8.8.8": true, "172.32.0.1": true, "100.128.0.1": true, "2606:4700::1": true,
		"example.com": true, "local.example.com": true, "notlocal.com": true, "evil-ts.net": true,
	} {
		if got := UnencryptedUpstream("http", host); got != want {
			t.Errorf("http %s = %v, want %v", host, got, want)
		}
		if UnencryptedUpstream("https", host) {
			t.Errorf("https %s reported as unencrypted", host)
		}
	}
}
