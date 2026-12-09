package audit

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// secretKeyParts is the ONE list of key parts that name a secret: English first, then a conservative set of localised words (password, passphrase, token,
// secret, api key, credential, private key, session cookie) for ru, uk, bg, el, es, pt, fr, it, de, nl, sv, da, no, fi, pl, cs, hu, tr, id, vi, ja, zh, ko,
// ar, he, th and hi. Every part is already in folded form (see foldKey) and is at least 3 characters, or 2 for Han, kana and Hangul. Matching is a substring
// match after folding, as for the English parts, so it over-redacts rather than misses; the list is not exhaustive and a new part needs a new migration.
// Migration 810 repeats the list in audit.secret_key (the database check for a caller that skips this redactor); TestSecretKeyPartsEqualTheSQLList parses both
// and fails when the sets differ, and the dbtest compares the two functions on homoglyph, fullwidth, invisible-character and localised keys.
var secretKeyParts = []string{
	"password", "passwd", "pwd", "passphrase", "secret", "token", "apikey", "authorization", "bearer", "cookie", "privatekey", "signingkey",
	"configenc", "credential", "парол", "токен", "секрет", "апиключ", "приватныйключ", "приватнийключ", "ключдоступа", "куки", "таємниц", "κωδικοσ",
	"κωδικόσ", "μυστικο", "μυστικό", "contraseña", "contrasena", "senha", "segredo", "credencial", "motdepasse", "mdp", "jeton", "segreto", "passwort",
	"kennwort", "geheim", "zugangsdaten", "wachtwoord", "lösenord", "losenord", "adgangskode", "kodeord", "passord", "salasana", "hasło", "haslo",
	"sekret", "heslo", "jelszó", "jelszo", "şifre", "sifre", "katasandi", "rahasia", "matkhau", "mậtkhẩu", "パスワード", "パスコード", "トークン", "秘密", "暗証", "密码",
	"密碼", "口令", "令牌", "密钥", "密鑰", "비밀번호", "암호", "토큰", "비밀", "كلمةالمرور", "كلمةالسر", "رمز", "سري", "סיסמה", "סיסמא", "รหัสผ่าน", "पासवर्ड", "टोकन",
	"गुप्त"}

// foldUpper and foldLower are the case fold of foldKey: ASCII, Latin-1, a few Latin Extended letters, Cyrillic and Greek (final sigma becomes sigma). They are
// explicit so the fold does not depend on a database locale; audit.secret_key carries the same two strings and a test compares them.
const (
	foldUpper = "ABCDEFGHIJKLMNOPQRSTUVWXYZÀÁÂÃÄÅÆÇÈÉÊËÌÍÎÏÐÑÒÓÔÕÖØÙÚÛÜÝÞİŞĞŁŚŹŻĆŃĄĘАБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯЄІЇҐΑΒΓΔΕΖΗΘΙΚΛΜΝΞΟΠΡΣΤΥΦΧΨΩΆΈΉΊΌΎΏς"
	foldLower = "abcdefghijklmnopqrstuvwxyzàáâãäåæçèéêëìíîïðñòóôõöøùúûüýþişğłśźżćńąęабвгдеёжзийклмнопрстуфхцчшщъыьэюяєіїґαβγδεζηθικλμνξοπρστυφχψωάέήίόύώσ"
)

// stripped reports a rune that foldKey removes: a separator or an invisible format character (the class of audit.secret_key).
func stripped(r rune) bool {
	return r == '-' || r == '_' || r == '.' || r == ' ' || r == 0xAD || (r >= 0x200B && r <= 0x200F) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2060 && r <= 0x2064) || r == 0xFEFF
}

// foldKey is NFKC (fullwidth and compatibility letters become ASCII), then the explicit case fold (locale-free, as the SQL translate), then the stripped
// runes removed.
func foldKey(k string) string {
	up, lo := []rune(foldUpper), []rune(foldLower)
	return strings.Map(func(r rune) rune {
		if stripped(r) {
			return -1
		}
		for i, u := range up {
			if u == r {
				return lo[i]
			}
		}
		return r
	}, norm.NFKC.String(k))
}

// mixedScript is true for a key that mixes ASCII letters with Greek or Cyrillic letters, which NFKC keeps apart from the ASCII ones they resemble
// (a Cyrillic "е" in "token"): such a key counts as secret-like. A key written entirely in one script is not affected.
func mixedScript(k string) bool {
	ascii, other := false, false
	for _, r := range norm.NFKC.String(k) {
		ascii = ascii || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		other = other || (r >= 0x370 && r <= 0x52F)
	}
	return ascii && other
}

func secretKey(k string) bool {
	n := foldKey(k)
	for _, p := range secretKeyParts {
		if strings.Contains(n, p) {
			return true
		}
	}
	return mixedScript(k)
}
