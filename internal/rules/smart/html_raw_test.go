package smart

import "testing"

func TestRawTextEndTagNeedsADelimiter(t *testing.T) {
	runPlacements(t, []placement{
		{"scriptfoo does not close", `<script></scriptfoo>const x="` + x + `"</script>`, false},
		{"script x closes", `<script>a</script x>` + x, true},
		{"uppercase with slash closes", `<script>a</SCRIPT/>` + x, true},
		{"newline delimiter closes", "<script>a</script\n>" + x, true},
		{"tab delimiter closes", "<script>a</script\t>" + x, true},
		{"plain close", `<script>a</script>` + x, true},
		{"truncated name stays raw", `<script></scrip>` + x, false},
		{"end tag cut by end of text stays raw", `<script></script`, true},
		{"cut then expression is raw", `<script></script` + x, false},
		{"digit continues the name", `<script></script1>` + x, false},
		{"dash continues the name", `<script></script-x>` + x, false},
		{"style foo does not close", `<style></stylefoo>a{b:` + x + `}</style>`, false},
		{"style closes", `<style>a{}</STYLE >` + x, true},
		{"iframe suffix", `<iframe></iframes>` + x, false},
		{"iframe closes", `<iframe></iframe>` + x, true},
		{"plaintext never ends", `<plaintext></plaintext>` + x, false},
		{"script close inside text of other element", `<script>a</style>` + x, false},
	})
}
