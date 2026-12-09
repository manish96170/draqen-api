package migrate

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const scramIterations = 4096

var (
	refPattern      = regexp.MustCompile(`^[a-z][a-z0-9]{1,7}:[A-Za-z0-9_./:@+=#-]{1,512}$`)
	verifierPattern = regexp.MustCompile(`^SCRAM-SHA-256\$[0-9]{1,6}:[A-Za-z0-9+/=]+\$[A-Za-z0-9+/=]+:[A-Za-z0-9+/=]+$`)
)

func isLoginRole(r string) bool { return slices.Contains(LoginRoles, r) }

// roleVerifier is the SCRAM-SHA-256 verifier of one login role. The plaintext never reaches the server (psql \password does the same), so it cannot
// show up in a statement log.
type roleVerifier struct{ role, verifier string }

// verifiers resolves every reference, in role order, and derives the verifiers. A resolver failure keeps only the role: its text may carry the secret.
func (p RolesParams) verifiers(ctx context.Context) ([]roleVerifier, error) {
	roles := make([]string, 0, len(p.Refs))
	for r := range p.Refs {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	out := make([]roleVerifier, 0, len(roles))
	for _, r := range roles {
		pw, err := p.Resolve(ctx, p.Refs[r])
		if err != nil {
			return nil, rolesErr("secret", "the secret of role "+r+" cannot be resolved", nil)
		}
		if !passwordOK(pw) {
			return nil, rolesErr("password", "the secret of role "+r+" is not 16 to 256 printable ASCII characters", nil)
		}
		v, err := scramVerifier(pw)
		if err != nil {
			return nil, rolesErr("password", "no verifier for role "+r, nil)
		}
		out = append(out, roleVerifier{r, v})
	}
	return out, nil
}

func passwordOK(pw string) bool {
	if len(pw) < 16 || len(pw) > 256 {
		return false
	}
	// the 16-character floor stays; a repeated single byte passes it and carries no entropy. Real strength is the generator's job (32 random bytes).
	return strings.IndexFunc(pw, func(r rune) bool { return r < 0x20 || r > 0x7e }) < 0 && strings.Count(pw, pw[:1]) != len(pw)
}

func scramVerifier(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	salted, err := pbkdf2.Key(sha256.New, pw, salt, scramIterations, 32)
	if err != nil {
		return "", err
	}
	mac := func(key []byte, msg string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	stored := sha256.Sum256(mac(salted, "Client Key"))
	e := base64.StdEncoding
	return "SCRAM-SHA-256$" + strconv.Itoa(scramIterations) + ":" + e.EncodeToString(salt) + "$" + e.EncodeToString(stored[:]) + ":" + e.EncodeToString(mac(salted, "Server Key")), nil
}
