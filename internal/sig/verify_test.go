package sig

import "testing"

func TestVerifyGitHub(t *testing.T) {
	payload := []byte(`{"event":"push","ref":"refs/heads/main"}`)
	secret := "whsec_test_123"
	mac := "sha256=" + Sign(payload, secret, "sha256")

	res := Verify(map[string]string{"X-Hub-Signature-256": mac}, payload, secret, "github", "")
	if !res.Checked || !res.Valid {
		t.Fatalf("expected valid signature, got %+v", res)
	}

	bad := Verify(map[string]string{"X-Hub-Signature-256": "sha256=deadbeef"}, payload, secret, "github", "")
	if !bad.Checked || bad.Valid {
		t.Fatalf("expected invalid signature, got %+v", bad)
	}

	missing := Verify(map[string]string{}, payload, secret, "github", "")
	if !missing.Checked || missing.Valid {
		t.Fatalf("expected missing header failure, got %+v", missing)
	}
}

func TestVerifyStripe(t *testing.T) {
	payload := []byte(`{"id":"evt_1","type":"invoice.paid"}`)
	secret := "whsec_stripe"
	ts := "1700000000"
	sigHex := Sign([]byte(ts+"."+string(payload)), secret, "sha256")
	header := "t=" + ts + ",v1=" + sigHex

	res := Verify(map[string]string{"stripe-signature": header}, payload, secret, "stripe", "")
	if !res.Checked || !res.Valid {
		t.Fatalf("expected valid stripe signature, got %+v", res)
	}
}

func TestVerifyCustomHMAC(t *testing.T) {
	payload := []byte(`hello=world`)
	secret := "mysecret"
	sigHex := Sign(payload, secret, "sha1")
	res := Verify(map[string]string{"X-Custom-Sig": "sha1=" + sigHex}, payload, secret, "hmac-sha1", "X-Custom-Sig")
	if !res.Checked || !res.Valid {
		t.Fatalf("expected valid custom hmac-sha1, got %+v", res)
	}
}

func BenchmarkVerifyGitHub(b *testing.B) {
	payload := []byte(`{"action":"opened","number":42,"repository":{"full_name":"acme/hooklab"}}`)
	secret := "whsec_bench"
	headers := map[string]string{"X-Hub-Signature-256": "sha256=" + Sign(payload, secret, "sha256")}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !Verify(headers, payload, secret, "github", "").Valid {
			b.Fatal("invalid")
		}
	}
}
