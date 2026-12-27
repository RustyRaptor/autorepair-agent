// Command autorepair-calibrate replays a saved corpus of upstream issues and
// PRs to choose the fuzzy-match threshold the framework uses in phase 2.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

type corpusFile struct {
	Source     string               `json:"source"`
	Candidates []upstream.Candidate `json:"candidates"`
}

func main() {
	var corpusPath, casesPath string
	flag.StringVar(&corpusPath, "corpus", "testdata/ejs_corpus.json", "saved upstream corpus")
	flag.StringVar(&casesPath, "cases", "", "labeled cases JSON (default: leave-one-out over the corpus)")
	flag.Parse()

	corpus, err := loadCorpus(corpusPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cases, err := loadCases(casesPath, corpus)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%d candidates, %d labeled cases\n\n", len(corpus.Candidates), len(cases))
	fmt.Println("threshold  precision  recall   matched  correct")
	for _, r := range upstream.Calibrate(cases, corpus.Candidates, thresholds()) {
		fmt.Printf("%9.2f  %9.2f  %6.2f  %7d  %7d\n", r.Threshold, r.Precision, r.Recall, r.Matched, r.Correct)
	}
}

func thresholds() []float64 {
	out := make([]float64, 0, 13)
	for i := 20; i <= 80; i += 5 {
		out = append(out, float64(i)/100)
	}
	return out
}

func loadCorpus(path string) (corpusFile, error) {
	var c corpusFile
	b, err := os.ReadFile(path) //nolint:gosec // approved: ziad 2026-12-22 developer tool reads the corpus path it was given
	if err != nil {
		return c, fmt.Errorf("read corpus: %w", err)
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("decode corpus: %w", err)
	}
	return c, nil
}

// loadCases uses an explicit case file, or builds leave-one-out cases from the
// corpus: each issue that reads like a failure report is its own right answer.
func loadCases(path string, corpus corpusFile) ([]upstream.Labeled, error) {
	if path != "" {
		b, err := os.ReadFile(path) //nolint:gosec // approved: ziad 2026-12-22 developer tool reads the cases path it was given
		if err != nil {
			return nil, fmt.Errorf("read cases: %w", err)
		}
		var cases []upstream.Labeled
		if err := json.Unmarshal(b, &cases); err != nil {
			return nil, fmt.Errorf("decode cases: %w", err)
		}
		return cases, nil
	}
	cases := make([]upstream.Labeled, 0, len(corpus.Candidates))
	for _, c := range corpus.Candidates {
		if c.IsPR || !looksLikeFailureReport(c.Title+"\n"+c.Body) {
			continue
		}
		cases = append(cases, upstream.Labeled{
			ErrorText: c.Title + "\n" + c.Body,
			Relevant:  []int{c.Number},
		})
	}
	return cases, nil
}

func looksLikeFailureReport(text string) bool {
	lower := strings.ToLower(text)
	for _, k := range []string{"typeerror", "error", "failed", "challenge", "not a function", "exception"} {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}
