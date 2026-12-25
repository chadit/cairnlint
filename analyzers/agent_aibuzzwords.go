package analyzers

import (
	"go/token"
	"regexp"

	"golang.org/x/tools/go/analysis"
)

// aiBuzzwordPatterns groups the writing-style rule's forbidden vocabulary by
// category so the diagnostic names the rule section. Single-word patterns use
// word boundaries to avoid matching inside longer words.
//
// The pointer field leads so the garbage collector stops scanning after the
// string header, which is the ordering govet's fieldalignment check wants.
//
//nolint:gochecknoglobals // read-only table shared by every pass
var aiBuzzwordPatterns = []struct {
	pattern  *regexp.Regexp
	category string
}{
	{
		category: "AI buzzword",
		pattern: regexp.MustCompile(
			`(?i)\b(delve|robust|resilient|innovate|innovative|extensive|leverage|utilize|seamless|seamlessly|empower|empowering|comprehensive|holistic|streamline|paradigm|synergy|tapestry|kaleidoscope|realm|pivotal|nuanced|vital|foster|showcase|meticulous|harness|embark|aligns|underscores)\b`,
		),
	},
	{
		category: "AI buzzword phrase",
		pattern: regexp.MustCompile(
			`(?i)(dive deep|dive in|cutting-edge|state-of-the-art|next-generation|game-changing|at the forefront|nail on the head|smoking gun|silver bullet|low hanging fruit|touch base|circle back|move the needle|drive results|take it to the next level|at the end of the day|ever-evolving landscape|best practices|unlock the potential|unleash the power|pave the way)`,
		),
	},
	{
		category: "hedging phrase",
		pattern: regexp.MustCompile(
			`(?i)(generally speaking|it can be argued that|it is worth noting that|it is important to consider|it could be said that|some people say|studies show|experts believe)`,
		),
	},
	{
		category: "formal transition",
		pattern: regexp.MustCompile(
			`(?i)(\b(furthermore|moreover|additionally|subsequently|accordingly|consequently)\b|it is important to note|it should be noted|in conclusion|to summarize)`,
		),
	},
	{
		category: "opening cliche",
		pattern: regexp.MustCompile(
			`(?i)(in today's world|in today's fast-paced world|in the age of|as we all know|it is widely known that|it has been observed that|in the ever-evolving landscape)`,
		),
	},
	{
		category: "academic transition",
		pattern: regexp.MustCompile(
			`(?i)(let's look at a real-world scenario|let's take a look at|imagine you are|picture this|picture yourself|consider the following|at its core|at a fundamental level|when you break it down|when you really think about it)`,
		),
	},
	{
		category: "closing cliche",
		pattern: regexp.MustCompile(
			`(?i)(by following these steps|by internalizing these principles|all in all)`,
		),
	},
	{
		category: "preachy universal",
		pattern: regexp.MustCompile(
			`(?i)\b(we all|everyone knows|as humans|in society)\b`,
		),
	},
}

// agentAIBuzzwordsAnalyzer returns an agent-only analyzer that scans
// comments for AI-flavored vocabulary, hedging, formal transitions,
// clichés, and preachy universals. False-positive risk is real because
// several entries on the list are also ordinary technical vocabulary.
// Agent mode lets an LLM triage the hits.
func agentAIBuzzwordsAnalyzer() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "aibuzzwords",
		Doc:  "[agent] flags AI-flavored vocabulary, hedging, and clichés in comments (writing-style rules)",
		Run:  runAgentAIBuzzwords,
	}
}

// runAgentAIBuzzwords has no exemption for test files, because generated
// wording shows up in their comments too.
func runAgentAIBuzzwords(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		for _, cg := range file.Comments {
			for _, comment := range cg.List {
				checkCommentForBuzzwords(pass, comment.Pos(), comment.Text)
			}
		}
	}

	return nil, nil //nolint:nilnil // analysis.Analyzer contract requires (nil, nil) for no results
}

// checkCommentForBuzzwords reports one diagnostic per category match on
// the comment at pos. Multiple categories can fire on the same comment,
// each surfaced separately so an LLM can triage by rule section.
func checkCommentForBuzzwords(pass *analysis.Pass, pos token.Pos, text string) {
	for _, entry := range aiBuzzwordPatterns {
		match := entry.pattern.FindString(text)
		if match == "" {
			continue
		}

		pass.Reportf(pos, "[agent] %s %q in comment; check writing-style rules", entry.category, match)
	}
}
