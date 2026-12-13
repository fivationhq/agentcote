package main

import (
	"encoding/base32"
	"encoding/base64"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestComputeTOTPRFC6238Vector(t *testing.T) {
	// RFC 6238 Appendix B SHA-1 test seed: "12345678901234567890"
	rfcSeed := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))

	cases := []struct {
		unix int64
		want string
	}{
		{59, "287082"},         // 94287082 mod 10^6
		{1111111109, "081804"}, // 07081804 mod 10^6
		{1111111111, "050471"}, // 14050471 mod 10^6
		{1234567890, "005924"}, // 89005924 mod 10^6
	}
	for _, tc := range cases {
		got, err := ComputeTOTP(rfcSeed, tc.unix/30)
		if err != nil {
			t.Fatalf("ComputeTOTP(%d): %v", tc.unix, err)
		}
		if got != tc.want {
			t.Fatalf("ComputeTOTP(unix=%d) = %q, want %q", tc.unix, got, tc.want)
		}
	}
}

func TestVerifyTOTPSkewAndReplay(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	if len(secret) != 32 {
		t.Fatalf("expected 32-char Base32 secret, got len=%d (%q)", len(secret), secret)
	}

	now := time.Unix(1_700_000_000, 0).UTC()
	curStep := now.Unix() / 30

	codePrev, _ := ComputeTOTP(secret, curStep-1)
	codeCur, _ := ComputeTOTP(secret, curStep)
	codeNext, _ := ComputeTOTP(secret, curStep+1)
	codeOld, _ := ComputeTOTP(secret, curStep-2)
	codeFar, _ := ComputeTOTP(secret, curStep+2)

	// Accepts -1, 0, +1 (including formatted with dash/spaces)
	if step, ok := VerifyTOTP(secret, codePrev[:3]+"-"+codePrev[3:], now, 0); !ok || step != curStep-1 {
		t.Fatalf("expected cur-1 accepted, got step=%d ok=%v", step, ok)
	}
	if step, ok := VerifyTOTP(secret, " "+codeCur+" ", now, 0); !ok || step != curStep {
		t.Fatalf("expected cur accepted, got step=%d ok=%v", step, ok)
	}
	if step, ok := VerifyTOTP(secret, codeNext, now, 0); !ok || step != curStep+1 {
		t.Fatalf("expected cur+1 accepted, got step=%d ok=%v", step, ok)
	}

	// Rejects -2 and +2
	if _, ok := VerifyTOTP(secret, codeOld, now, 0); ok {
		t.Fatalf("expected cur-2 rejected")
	}
	if _, ok := VerifyTOTP(secret, codeFar, now, 0); ok {
		t.Fatalf("expected cur+2 rejected")
	}

	// Replay rejection: if lastUsedStep == curStep, curStep and curStep-1 must be rejected, curStep+1 allowed
	if _, ok := VerifyTOTP(secret, codeCur, now, curStep); ok {
		t.Fatalf("expected replay of curStep rejected")
	}
	if _, ok := VerifyTOTP(secret, codePrev, now, curStep); ok {
		t.Fatalf("expected older step cur-1 rejected when lastUsedStep==curStep")
	}
	if step, ok := VerifyTOTP(secret, codeNext, now, curStep); !ok || step != curStep+1 {
		t.Fatalf("expected cur+1 allowed when lastUsedStep==curStep, got step=%d ok=%v", step, ok)
	}
}

func TestBuildOTPAuthURIAndQRSVG(t *testing.T) {
	const secret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	uri := BuildOTPAuthURI("AgentCote", "owner@example.com", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/AgentCote:owner@example.com?") {
		t.Fatalf("unexpected otpauth URI prefix: %s", uri)
	}
	for _, want := range []string{"secret=" + secret, "issuer=AgentCote", "algorithm=SHA1", "digits=6", "period=30"} {
		if !strings.Contains(uri, want) {
			t.Fatalf("otpauth URI missing %q: %s", want, uri)
		}
	}

	dataURL, err := RenderQRSVGDataURL(uri)
	if err != nil {
		t.Fatalf("RenderQRSVGDataURL: %v", err)
	}
	const prefix = "data:image/svg+xml;base64,"
	if !strings.HasPrefix(dataURL, prefix) {
		t.Fatalf("expected SVG data URL prefix, got %q", dataURL[:min(40, len(dataURL))])
	}
	svgBytes, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, prefix))
	if err != nil {
		t.Fatalf("decode base64 SVG: %v", err)
	}
	svg := string(svgBytes)
	for _, want := range []string{`<svg xmlns="http://www.w3.org/2000/svg"`, `shape-rendering="crispEdges"`, `#FFFFFF`, `#1F2A37`} {
		if !strings.Contains(svg, want) {
			t.Fatalf("QR SVG missing %q", want)
		}
	}
}

func TestRecoveryCodesSingleUse(t *testing.T) {
	plain, hashes, err := GenerateRecoveryCodes(8)
	if err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	if len(plain) != 8 || len(hashes) != 8 {
		t.Fatalf("expected 8 codes and 8 hashes, got %d / %d", len(plain), len(hashes))
	}
	codeRe := regexp.MustCompile(`^[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{4}-[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{4}$`)
	for _, c := range plain {
		if !codeRe.MatchString(c) {
			t.Fatalf("unexpected recovery code format: %q", c)
		}
	}

	// Consume code #2 in lowercase without dash
	candidate := strings.ToLower(strings.ReplaceAll(plain[2], "-", ""))
	rem, ok := ConsumeRecoveryCode(hashes, candidate)
	if !ok || len(rem) != 7 {
		t.Fatalf("expected recovery code consumption to succeed with 7 remaining, got ok=%v len=%d", ok, len(rem))
	}
	// Replay must fail
	if rem2, ok2 := ConsumeRecoveryCode(rem, plain[2]); ok2 || len(rem2) != 7 {
		t.Fatalf("expected recovery code replay to fail, got ok=%v len=%d", ok2, len(rem2))
	}
	// Garbage code fails
	if _, ok3 := ConsumeRecoveryCode(rem, "ZZZZ-ZZZZ"); ok3 {
		t.Fatalf("expected invalid recovery code to fail")
	}
}
