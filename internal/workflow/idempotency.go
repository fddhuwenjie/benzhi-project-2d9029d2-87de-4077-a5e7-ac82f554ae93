package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func commandFingerprint(operation string, command any) string {
	payload, err := json.Marshal(struct {
		Operation string `json:"operation"`
		Command   any    `json:"command"`
	}{Operation: operation, Command: command})
	if err != nil {
		payload = []byte(operation)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}
