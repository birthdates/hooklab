package sig

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"strings"
)

// Result describes the outcome of verifying a webhook signature.
type Result struct {
	Checked  bool   `json:"checked"`
	Valid    bool   `json:"valid"`
	Scheme   string `json:"scheme,omitempty"`
	Header   string `json:"header,omitempty"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Message  string `json:"message,omitempty"`
}

// Sign computes an HMAC hex digest for payload using the given secret and algorithm ("sha256" or "sha1").
func Sign(payload []byte, secret, algo string) string {
	var h func() hash.Hash
	if strings.EqualFold(algo, "sha1") {
		h = sha1.New
	} else {
		h = sha256.New
	}
	mac := hmac.New(h, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// Verify checks a webhook delivery's headers against the expected secret and scheme.
// Supported schemes: "github" (X-Hub-Signature-256), "stripe" (Stripe-Signature),
// "hmac-sha256", "hmac-sha1".
func Verify(headers map[string]string, payload []byte, secret, scheme, customHeader string) Result {
	if secret == "" {
		return Result{Checked: false, Valid: false, Message: "no secret configured"}
	}
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if scheme == "" {
		scheme = "github"
	}

	switch scheme {
	case "github":
		header := "X-Hub-Signature-256"
		raw := getHeaderFold(headers, header)
		if raw == "" {
			return Result{Checked: true, Valid: false, Scheme: scheme, Header: header, Message: "missing X-Hub-Signature-256 header"}
		}
		actual := strings.TrimPrefix(raw, "sha256=")
		expected := Sign(payload, secret, "sha256")
		valid := hmac.Equal([]byte(strings.ToLower(actual)), []byte(expected))
		msg := "signature valid"
		if !valid {
			msg = "signature mismatch"
		}
		return Result{
			Checked:  true,
			Valid:    valid,
			Scheme:   scheme,
			Header:   header,
			Expected: "sha256=" + expected,
			Actual:   raw,
			Message:  msg,
		}

	case "stripe":
		header := "Stripe-Signature"
		raw := getHeaderFold(headers, header)
		if raw == "" {
			return Result{Checked: true, Valid: false, Scheme: scheme, Header: header, Message: "missing Stripe-Signature header"}
		}
		var ts, v1 string
		for _, part := range strings.Split(raw, ",") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) != 2 {
				continue
			}
			switch kv[0] {
			case "t":
				ts = kv[1]
			case "v1":
				v1 = kv[1]
			}
		}
		if ts == "" || v1 == "" {
			return Result{Checked: true, Valid: false, Scheme: scheme, Header: header, Actual: raw, Message: "malformed Stripe-Signature header"}
		}
		signed := make([]byte, 0, len(ts)+1+len(payload))
		signed = append(signed, ts...)
		signed = append(signed, '.')
		signed = append(signed, payload...)
		expected := Sign(signed, secret, "sha256")
		valid := hmac.Equal([]byte(strings.ToLower(v1)), []byte(expected))
		msg := "signature valid"
		if !valid {
			msg = "signature mismatch"
		}
		return Result{
			Checked:  true,
			Valid:    valid,
			Scheme:   scheme,
			Header:   header,
			Expected: "v1=" + expected,
			Actual:   "v1=" + v1,
			Message:  msg,
		}

	case "hmac-sha256", "hmac-sha1":
		header := customHeader
		if header == "" {
			header = "X-Signature"
		}
		raw := getHeaderFold(headers, header)
		if raw == "" {
			return Result{Checked: true, Valid: false, Scheme: scheme, Header: header, Message: "missing " + header + " header"}
		}
		algo := "sha256"
		prefix := "sha256="
		if scheme == "hmac-sha1" {
			algo = "sha1"
			prefix = "sha1="
		}
		actual := strings.TrimPrefix(raw, prefix)
		expected := Sign(payload, secret, algo)
		valid := hmac.Equal([]byte(strings.ToLower(actual)), []byte(expected))
		msg := "signature valid"
		if !valid {
			msg = "signature mismatch"
		}
		return Result{
			Checked:  true,
			Valid:    valid,
			Scheme:   scheme,
			Header:   header,
			Expected: expected,
			Actual:   actual,
			Message:  msg,
		}

	default:
		return Result{Checked: false, Valid: false, Scheme: scheme, Message: "unsupported signature scheme: " + scheme}
	}
}

func getHeaderFold(headers map[string]string, target string) string {
	for k, v := range headers {
		if strings.EqualFold(k, target) {
			return v
		}
	}
	return ""
}
