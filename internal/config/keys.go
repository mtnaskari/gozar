package config

import (
	"crypto/sha256"
	"crypto/subtle"
)

// matchKey compares the presented value with every key, hashing both sides so
// the time taken doesn't depend on how much of a key matched or on its length.
func matchKey(keys []Key, presented string) string {
	if presented == "" {
		return ""
	}
	p := sha256.Sum256([]byte(presented))
	found := ""
	for _, k := range keys {
		h := sha256.Sum256([]byte(k.Key))
		if subtle.ConstantTimeCompare(p[:], h[:]) == 1 {
			found = k.Name
		}
	}
	return found
}
