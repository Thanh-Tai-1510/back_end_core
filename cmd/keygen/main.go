// Command keygen prints a new Ed25519 delegation signing key as env lines.
//
//	go run ./cmd/keygen >> .env      (dev)
//
// In prod put the value in the secret store, never in a file in the repo. To rotate:
// generate a key with a new DELEGATION_KEY_ID, deploy it, and keep the old public key
// in the verifier until the last token it signed has expired (5 minutes).
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"time"
)

func main() {
	seed := make([]byte, ed25519.SeedSize)
	_, _ = rand.Read(seed) // crypto/rand.Read never fails (Go ≥ 1.24)
	kid := "k" + time.Now().UTC().Format("20060102")
	_, err := fmt.Fprintf(os.Stdout, "DELEGATION_KEY_ID=%s\nDELEGATION_PRIVATE_KEY=%s\n",
		kid, base64.StdEncoding.EncodeToString(seed))
	if err != nil {
		os.Exit(1)
	}
}
