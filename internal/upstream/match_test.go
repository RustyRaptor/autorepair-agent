package upstream

import "testing"

func TestNormalizeDropsNoiseAndKeepsErrorWords(t *testing.T) {
	got := Normalize("TypeError: a.addOnDisposeCallback is not a function at https://www.youtube.com/s/player/05a4ffc0/base.js")
	joined := ""
	for _, tok := range got {
		joined += tok + " "
	}
	for _, want := range []string{"typeerror", "addondisposecallback", "function"} {
		if !contains(got, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
	for _, want := range []string{"youtube", "base", "05a4ffc0", "is"} {
		if contains(got, want) {
			t.Fatalf("noise %q kept in %q", want, joined)
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestScoreSeparatesTheRightIssueFromNoise(t *testing.T) {
	errorText := `Error solving n challenge request using "deno" provider: TypeError: a.addOnDisposeCallback is not a function`
	right := Candidate{Number: 79, Title: "Player 05a4ffc0: TypeError a.addOnDisposeCallback is not a function (preprocessing drops g.z inheritance call)", Body: "The n challenge isn't solved, formats are missing."}
	noise := Candidate{Number: 72, Title: "yt-dlp-ejs is not included in the default dependency group", Body: "Bun support is now limited and deprecated."}
	if Score(errorText, right.Title+"\n"+right.Body) <= Score(errorText, noise.Title+"\n"+noise.Body) {
		t.Fatal("the matching issue must score higher than unrelated prose")
	}
	if Score(errorText, "") != 0 || Score("", "anything") != 0 {
		t.Fatal("empty text must score zero")
	}
}

func TestMatchOrdersByScoreAndAppliesThreshold(t *testing.T) {
	corpus := []Candidate{
		{Number: 1, Title: "unrelated", Body: "loading formats failed to load"},
		{Number: 2, Title: "n challenge solving failed", Body: "addOnDisposeCallback is not a function"},
	}
	hits := Match("n challenge solving failed: addOnDisposeCallback is not a function", corpus, 0.5)
	if len(hits) == 0 || hits[0].Number != 2 {
		t.Fatalf("hits %+v", hits)
	}
	for i := 1; i < len(hits); i++ {
		if hits[i].Score > hits[i-1].Score {
			t.Fatal("hits must be sorted best first")
		}
	}
	if got := Match("nothing like it", corpus, 0.9); len(got) != 0 {
		t.Fatalf("threshold ignored: %+v", got)
	}
}

func TestCalibrateReportsPrecisionAndRecall(t *testing.T) {
	corpus := []Candidate{
		{Number: 79, Title: "Player 05a4ffc0 TypeError addOnDisposeCallback", Body: "n challenge isn't solved"},
		{Number: 70, Title: "Bun support deprecated", Body: "unrelated"},
	}
	cases := []Labeled{{ErrorText: "TypeError: a.addOnDisposeCallback is not a function", Relevant: []int{79}}}
	reports := Calibrate(cases, corpus, []float64{0.1, 0.95})
	if len(reports) != 2 {
		t.Fatalf("reports %+v", reports)
	}
	if reports[0].Recall != 1 || reports[0].Matched == 0 {
		t.Fatalf("low threshold should find the issue: %+v", reports[0])
	}
	if reports[1].Matched != 0 {
		t.Fatalf("high threshold should match nothing: %+v", reports[1])
	}
}
