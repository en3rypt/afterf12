package auth

import (
	"encoding/base32"
	"strings"
)

// codeLetters is what a typed code is written in: the digits and the capital
// letters without I, L, O and U, which are taken for others.
var codeLetters = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

const codeGroup = 5 // letters between two dashes

// Spell writes a pairing secret in letters, to be typed: 26 of them for its 16
// bytes, in groups of five. The 2 bits over are zero. It is the whole secret, so
// nothing is weaker than with the picture. Reading it is the phone's part.
func Spell(secret []byte) string {
	var code strings.Builder
	for i, letter := range codeLetters.EncodeToString(secret) {
		if i > 0 && i%codeGroup == 0 {
			code.WriteByte('-')
		}
		code.WriteRune(letter)
	}
	return code.String()
}
