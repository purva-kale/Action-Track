package chains

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// canonicalText is the text used for identity: status marker and due phrase
// excluded, lowercase, whitespace collapsed. Unlike Normalize it keeps word
// order and stopwords, so a real wording edit changes the key.
func canonicalText(text string) string {
	s := stripDue(strings.TrimSpace(markerRe.ReplaceAllString(text, "")), "")
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// IdentityKey is the stable identity of an item (FR-7.1): relative file path,
// canonical text and the ordinal among identical texts in that file.
func IdentityKey(file, text string, ordinal int) string {
	h := sha256.New()
	h.Write([]byte(file))
	h.Write([]byte{0})
	h.Write([]byte(canonicalText(text)))
	h.Write([]byte{0})
	h.Write([]byte(strconv.Itoa(ordinal)))
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// FileKeys returns the identity key of every item text of one file, in order.
// Items with identical canonical text get ordinals 0, 1, 2… in file order
// (FR-6.6), so they stay distinct and each keeps a stable key.
func FileKeys(file string, texts []string) []string {
	count := map[string]int{}
	keys := make([]string, len(texts))
	for i, t := range texts {
		c := canonicalText(t)
		keys[i] = IdentityKey(file, t, count[c])
		count[c]++
	}
	return keys
}
