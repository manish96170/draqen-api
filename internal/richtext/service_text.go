package richtext

// ToText returns the plain text of a document, identical to Derived.Text of Normalize: blocks are joined by a newline,
// table cells by a tab, a hard break is a newline, an emoji is :shortcode:, an image its alt text. Mentions and issue
// links contribute nothing (RULE-5). Whitespace is not collapsed.
func ToText(d Doc) (string, error) {
	root, err := loadDoc(d)
	if root == nil || err != nil {
		return "", err
	}
	return textOf(root), nil
}
