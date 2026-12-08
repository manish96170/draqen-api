package smart

import "testing"

func TestRiskyOpenersRejectEveryExpression(t *testing.T) {
	runPlacements(t, []placement{
		{"double escaped script", `<script><!--<script></script>` + x + `</script>`, false},
		{"svg style href breakout", `<svg><style><a href="</style>` + x + `">k</a></svg>`, false},
		{"noscript href breakout", `<noscript><a href="</noscript>` + x + `">k</a></noscript>`, false},
		{"script", `<script>a</script>` + x, false},
		{"script uppercase", `<SCRIPT>a</SCRIPT>` + x, false},
		{"script mixed case", `<ScRiPt>` + x, false},
		{"script tab delimiter", "<script\t>" + x, false},
		{"script newline delimiter", "<script\n>" + x, false},
		{"script slash delimiter", `<script/src=a>` + x, false},
		{"script closing tag only", `</script>` + x, false},
		{"script at end of literal", `<script` + x, false},
		{"svg", `<svg>` + x, false},
		{"svg onload", `<svg/onload=a>` + x, false},
		{"svg uppercase", `<SVG>` + x, false},
		{"math", `<math>` + x, false},
		{"math closing", `</math>` + x, false},
		{"noscript", `<noscript>` + x, false},
		{"template", `<template>` + x, false},
		{"iframe", `<iframe>` + x, false},
		{"object", `<object data=a>` + x, false},
		{"embed", `<embed src=a>` + x, false},
		{"applet", `<applet>` + x, false},
		{"frame", `<frame>` + x, false},
		{"frameset", `<frameset>` + x, false},
		{"noembed", `<noembed>` + x, false},
		{"noframes", `<noframes>` + x, false},
		{"xmp", `<xmp>` + x, false},
		{"plaintext", `<plaintext>` + x, false},
		{"base", `<base href="/">` + x, false},
		{"meta", `<meta charset="u">` + x, false},
		{"link", `<link rel=a>` + x, false},
		{"style", `<style>a{}</style>` + x, false},
		{"comment", `<!-- c -->` + x, false},
		{"comment before", x + `<!--`, false},
		{"cdata", `<![CDATA[a]]>` + x, false},
		{"doctype", `<!DOCTYPE html>` + x, false},
		{"processing instruction", `<?xml a?>` + x, false},
		{"bogus comment from end tag", `</ ` + x, false},
		{"bogus comment digit", `</1>` + x, false},
		{"empty end tag is fine", `</>` + x, true},
		{"opener far from expression", `<p>a</p><svg></svg><p>b</p><p>` + x + `</p>`, false},
		{"opener after expression", `<p>` + x + `</p><svg>`, false},
		{"two expressions both refused", x + `<math>` + x, false},
		{"quoted attribute still refused", `<svg><a title="` + x + `">`, false},
		{"unknown element is fine", `<scriptfoo>` + x + `</scriptfoo>`, true},
		{"svgx element is fine", `<svgx>` + x, true},
		{"less-than before space is text", `a < script ` + x, true},
		{"no expression with script", `<script>var a=1;</script><svg></svg><!-- c -->`, true},
		{"no expression with style", `<style>a{}</style><noscript>x</noscript>`, true},
		{"ordinary text", `<p>` + x + `</p>`, true},
		{"ordinary quoted attribute", `<a title="` + x + `" class='k'>` + x + `</a>`, true},
		{"href with safe prefix", `<a href="/x/{{issue.title|urlencode}}">`, true},
		{"img alt single quoted", `<img alt='` + x + `'>`, true},
	})
}

func TestNoExpressionTemplateIsNeverRefused(t *testing.T) {
	for _, src := range []string{`<script>alert(1)</script>`, `<svg onload=a>`, `<!-- c -->`, `<noscript>`} {
		if errs := mustParse(t, src).CheckHTMLContext(); len(errs) != 0 {
			t.Fatalf("%q: %v", src, errs)
		}
	}
}
