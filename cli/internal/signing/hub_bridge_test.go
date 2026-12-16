package signing

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestHubBridge is driven by server/itest (TestRoomApprovalDashboardToGoEndToEnd), which
// cannot import this internal package. It is skipped unless COTE_BRIDGE_MODE is set.
// sign: reads {room_id,message_id,seq,body} from COTE_BRIDGE_IN, writes the envelope to COTE_BRIDGE_OUT.
// verify: reads a hub chat message from COTE_BRIDGE_IN and verifies it as `cote collab read` does.
func TestHubBridge(t *testing.T) {
	mode := os.Getenv("COTE_BRIDGE_MODE")
	if mode == "" {
		t.Skip("hub bridge only runs from server/itest")
	}
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	raw, err := os.ReadFile(os.Getenv("COTE_BRIDGE_IN"))
	if err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "sign":
		var in struct {
			RoomID    string `json:"room_id"`
			MessageID string `json:"message_id"`
			Seq       int    `json:"seq"`
			Body      string `json:"body"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Unix()
		env := SignRoomApprovalWithNonce(priv, in.RoomID, in.MessageID, in.Seq, "action-approve", in.Body, "00112233445566778899aabbccddeeff", at, at+3600)
		out, _ := json.Marshal(env)
		if err := os.WriteFile(os.Getenv("COTE_BRIDGE_OUT"), out, 0o600); err != nil {
			t.Fatal(err)
		}
	case "verify":
		var m struct {
			ID         string `json:"id"`
			Room       string `json:"room"`
			Seq        int    `json:"seq"`
			Body       string `json:"body"`
			SigVersion string `json:"sig_version"`
			SigKeyID   string `json:"sig_key_id"`
			SigNonce   string `json:"sig_nonce"`
			SigAt      int64  `json:"sig_at"`
			SigExpires int64  `json:"sig_expires"`
			Signature  string `json:"signature"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		// Same field mapping as cli/internal/cmd/collab.go (collab read).
		env := RoomApprovalEnvelope{
			RoomID: m.Room, MessageID: m.ID, Seq: m.Seq, Purpose: "action-approve", Body: m.Body,
			SigVersion: m.SigVersion, SigKeyID: m.SigKeyID, SigNonce: m.SigNonce,
			SigAt: m.SigAt, SigExpires: m.SigExpires, Signature: m.Signature,
		}
		if err := VerifyRoomApproval(base64.RawURLEncoding.EncodeToString(pub), KeyID(pub), env, time.Now()); err != nil {
			t.Fatalf("verify failed: %v", err)
		}
		// The itest checks this marker, so a skipped or unmatched run cannot pass silently.
		if err := os.WriteFile(os.Getenv("COTE_BRIDGE_OUT"), []byte("verified"), 0o600); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown mode %q", mode)
	}
}
