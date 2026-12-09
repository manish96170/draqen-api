package audit_test

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

// Keys are folded before they are matched: fullwidth and compatibility letters, case, separators, invisible characters, and a key that mixes ASCII with
// Greek or Cyrillic letters (homoglyphs NFKC keeps) all count; a key in one script, or an ordinary key, does not.
func TestRedactFoldsKeys(t *testing.T) {
	for _, k := range []string{"pwd", "signing_key", "Signing-Key", "bearer", "pass_word", "PASS.WORD", "ｔｏｋｅｎ", "ＡＰＩ＿ＫＥＹ", "to\u200bken", "pa\u00adss\u2060word",
		"t\u043eken", "s\u0435cret", "\u03b1pi_key", "refresh_t\u043eken_id"} {
		if got := redact(t, `{"`+k+`":"v","x":1}`); !strings.Contains(got, `":"[redacted]"`) {
			t.Errorf("%q kept its value: %s", k, got)
		}
	}
	for _, k := range []string{"name", "role", "ключ", "Größe", "label"} {
		if got := redact(t, `{"`+k+`":"v"}`); strings.Contains(got, "[redacted]") {
			t.Errorf("%q was redacted: %s", k, got)
		}
	}
}

// The deepest level a value may sit at is maxDepth (8): a container there must be empty, anything else is replaced; the database says the same.
func TestRedactDepth(t *testing.T) {
	if got := redact(t, `[[[[[[[[]]]]]]]]`); got != `[[[[[[[[]]]]]]]]` {
		t.Errorf("empty container at the deepest level: %s", got)
	}
	if got := redact(t, `[[[[[[[[1]]]]]]]]`); got != `[[[[[[["[truncated]"]]]]]]]` {
		t.Errorf("non-empty container at the deepest level: %s", got)
	}
	if got := redact(t, `[[[[[[[1]]]]]]]`); got != `[[[[[[[1]]]]]]]` {
		t.Errorf("a scalar at the deepest level: %s", got)
	}
}

// One list, two places: the part set of the Go redactor equals the one of audit.secret_key in the migration, and the depth constants agree.
func TestSecretKeyPartsEqualTheSQLList(t *testing.T) {
	b, err := os.ReadFile("../../../db/migrations/platform/20260101000810_audit_payload_writer.sql")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "CREATE FUNCTION audit.secret_key")
	m := regexp.MustCompile(`~ '\(([^)']+)\)'`).FindStringSubmatch(src[i:])
	if i < 0 || m == nil {
		t.Fatal("audit.secret_key or its part list not found")
	}
	sql := strings.Split(m[1], "|")
	goParts := append([]string(nil), audit.SecretKeyParts...)
	sort.Strings(sql)
	sort.Strings(goParts)
	if strings.Join(sql, ",") != strings.Join(goParts, ",") {
		t.Errorf("Go parts %v, SQL parts %v", goParts, sql)
	}
	if tr := regexp.MustCompile(`translate\(normalize\(p, NFKC\), '([^']+)', '([^']+)'\)`).FindStringSubmatch(src[i:]); tr == nil || tr[1] != audit.FoldUpper || tr[2] != audit.FoldLower {
		t.Error("the case fold of audit.secret_key differs from foldUpper and foldLower")
	}
	if !strings.Contains(src, fmt.Sprintf("IF p_depth > %d THEN", audit.MaxDepth)) {
		t.Errorf("audit.canon_json does not allow the depth %d of canon.go", audit.MaxDepth)
	}
}

// Every part is already folded (so a key that folds to it matches), long enough (3 characters, 2 for Han, kana and Hangul) and unique.
func TestSecretKeyPartsAreFoldedAndLongEnough(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range audit.SecretKeyParts {
		cjk := true
		for _, r := range p {
			cjk = cjk && (r >= 0x3040 && r <= 0x30FF || r >= 0x4E00 && r <= 0x9FFF || r >= 0xAC00 && r <= 0xD7AF)
		}
		if n := utf8.RuneCountInString(p); n < 3 && (!cjk || n < 2) {
			t.Errorf("part %q is too short", p)
		}
		if audit.FoldKey(p) != p {
			t.Errorf("part %q is not in folded form (%q)", p, audit.FoldKey(p))
		}
		if seen[p] {
			t.Errorf("part %q twice", p)
		}
		seen[p] = true
	}
}

// Secret words of other scripts, in several spellings (case, separators, fullwidth), are redacted by the Go path; ordinary keys of the same scripts are not.
func TestRedactLocalisedKeys(t *testing.T) {
	for _, k := range []string{"пароль", "Пароль_пользователя", "ПАРОЛЬ", "токен", "api_токен", "секрет", "client_секрет", "приватный_ключ", "апи ключ", "κωδικός", "ΚΩΔΙΚΟΣ", "Κωδικός πρόσβασης",
		"μυστικό", "contraseña", "CONTRASEÑA", "contrasena", "senha", "segredo", "mot_de_passe", "MDP", "jeton", "segreto", "Passwort", "kennwort", "Geheimnis", "wachtwoord",
		"lösenord", "adgangskode", "kodeord", "salasana", "hasło", "heslo", "jelszó", "şifre", "ŞİFRE", "kata_sandi", "rahasia", "mật khẩu", "パスワード", "ﾊﾟｽﾜｰﾄﾞ", "トークン",
		"秘密", "暗証番号", "密码", "密碼", "口令", "令牌", "密钥", "密鑰", "비밀번호", "암호", "토큰", "비밀", "كلمة المرور", "كلمة السر", "رمز", "סיסמה", "รหัสผ่าน", "पासवर्ड", "टोकन", "गुप्त"} {
		if got := redact(t, `{"`+k+`":"v"}`); !strings.Contains(got, `":"[redacted]"`) {
			t.Errorf("%q kept its value: %s", k, got)
		}
	}
	for _, k := range ordinaryKeys {
		if got := redact(t, `{"`+k+`":"v"}`); strings.Contains(got, "[redacted]") {
			t.Errorf("ordinary key %q was redacted: %s", k, got)
		}
	}
}

var ordinaryKeys = []string{"description", "title", "status", "name", "email", "locale", "role", "label", "url", "assignee", "priority", "created_at", "target_id", "team_name",
	"пользователь", "имя", "описание", "название", "статус", "почта", "κείμενο", "όνομα", "ονομα", "usuario", "nombre", "titulo", "utilisateur", "nom", "titre", "benutzer",
	"beschreibung", "gebruiker", "användare", "użytkownik", "kullanıcı", "名前", "タイトル", "説明", "状態", "名称", "标题", "名字", "用户", "이름", "제목", "설명", "الاسم", "العنوان", "שם", "ชื่อ", "नाम", "शीर्षक"}
