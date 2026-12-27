package upstream

import "sort"

// DefaultThreshold is the phase-2 match threshold, chosen by
// cmd/autorepair-calibrate over testdata/ejs_cases.json: precision 1.00,
// recall 0.83 at 0.65. Re-run the calibration when the corpus grows.
const DefaultThreshold = 0.65

// Candidate is one searchable upstream record.
type Candidate struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	IsPR   bool   `json:"is_pr"`
}

// Matched is a candidate above the threshold.
type Matched struct {
	Candidate
	Score float64 `json:"score"`
}

// Match returns candidates at or above threshold, best first.
func Match(errorText string, candidates []Candidate, threshold float64) []Matched {
	out := make([]Matched, 0, len(candidates))
	for _, c := range candidates {
		score := Score(errorText, c.Title+"\n"+c.Body)
		if score >= threshold {
			out = append(out, Matched{Candidate: c, Score: score})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].Number < out[j].Number
		}
		return out[i].Score > out[j].Score
	})
	return out
}

// Labeled is one calibration case: an error text with the issue numbers a
// human would call the right answer.
type Labeled struct {
	ErrorText string `json:"error_text"`
	Relevant  []int  `json:"relevant"`
}

// Report is precision and recall at one threshold.
type Report struct {
	Threshold float64 `json:"threshold"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
	Matched   int     `json:"matched"`
	Correct   int     `json:"correct"`
	Total     int     `json:"total"`
}

// Calibrate scores every labeled case against the candidate corpus at each
// threshold and returns one report per threshold.
func Calibrate(cases []Labeled, corpus []Candidate, thresholds []float64) []Report {
	reports := make([]Report, 0, len(thresholds))
	for _, th := range thresholds {
		reports = append(reports, evaluate(cases, corpus, th))
	}
	return reports
}

func evaluate(cases []Labeled, corpus []Candidate, threshold float64) Report {
	rep := Report{Threshold: threshold, Total: len(cases)}
	for _, c := range cases {
		matched, correct, found := scoreCase(c, corpus, threshold)
		rep.Matched += matched
		rep.Correct += correct
		if found {
			rep.Recall++
		}
	}
	if rep.Matched > 0 {
		rep.Precision = float64(rep.Correct) / float64(rep.Matched)
	}
	if rep.Total > 0 {
		rep.Recall /= float64(rep.Total)
	}
	return rep
}

// scoreCase reports how many candidates matched, how many were right, and
// whether at least one right answer was found.
func scoreCase(c Labeled, corpus []Candidate, threshold float64) (int, int, bool) {
	hits := Match(c.ErrorText, corpus, threshold)
	relevant := map[int]bool{}
	for _, n := range c.Relevant {
		relevant[n] = true
	}
	correct := 0
	for _, h := range hits {
		if relevant[h.Number] {
			correct++
		}
	}
	return len(hits), correct, correct > 0
}
