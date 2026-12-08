package smart

import "strings"

// lexNumber scans -?digits[.digits] starting at i and returns the end offset.
func lexNumber(src string, i int) (int, error) {
	j := i
	if src[j] == '-' {
		j++
	}
	start := j
	for j < len(src) && isDigit(src[j]) {
		j++
	}
	if j == start {
		return 0, errAt(CodeSyntax, i, "number expects digits")
	}
	if j+1 < len(src) && src[j] == '.' && isDigit(src[j+1]) {
		for j++; j < len(src) && isDigit(src[j]); j++ {
		}
	}
	return j, nil
}

// lexString scans a double-quoted string starting at i. Escapes: \" \\ \n \t. Returns the decoded text.
func lexString(src string, i int) (string, int, error) {
	var sb strings.Builder
	for j := i + 1; j < len(src); j++ {
		c := src[j]
		switch c {
		case '"':
			return sb.String(), j + 1, nil
		case '\\':
			j++
			if j >= len(src) {
				return "", 0, errAt(CodeSyntax, i, "unterminated string")
			}
			r, ok := strEsc[src[j]]
			if !ok {
				return "", 0, errAt(CodeSyntax, j, "unknown string escape %q", src[j])
			}
			sb.WriteByte(r)
		default:
			sb.WriteByte(c)
		}
		if sb.Len() > MaxStringArg {
			return "", 0, errAt(CodeLimit, i, "string argument longer than %d bytes", MaxStringArg)
		}
	}
	return "", 0, errAt(CodeSyntax, i, "unterminated string")
}

var strEsc = map[byte]byte{'"': '"', '\\': '\\', 'n': '\n', 't': '\t'}
