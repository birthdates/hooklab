package diff

import "strings"

// Op represents the diff operation for a line.
type Op string

const (
	Equal  Op = "equal"
	Add    Op = "add"
	Remove Op = "remove"
)

// Line represents a single line in a computed diff.
type Line struct {
	Op      Op     `json:"op"`
	Text    string `json:"text"`
	LeftNo  int    `json:"left_no,omitempty"`
	RightNo int    `json:"right_no,omitempty"`
}

// Result holds the diff lines and summary counts.
type Result struct {
	Lines   []Line `json:"lines"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Equal   int    `json:"equal"`
}

// Lines computes an LCS-based line diff between strings a and b.
func Lines(a, b string) Result {
	al := splitLines(a)
	bl := splitLines(b)
	m, n := len(al), len(bl)

	// DP table for LCS
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if al[i] == bl[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var res Result
	i, j := 0, 0
	for i < m && j < n {
		if al[i] == bl[j] {
			res.Lines = append(res.Lines, Line{Op: Equal, Text: al[i], LeftNo: i + 1, RightNo: j + 1})
			res.Equal++
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			res.Lines = append(res.Lines, Line{Op: Remove, Text: al[i], LeftNo: i + 1})
			res.Removed++
			i++
		} else {
			res.Lines = append(res.Lines, Line{Op: Add, Text: bl[j], RightNo: j + 1})
			res.Added++
			j++
		}
	}
	for i < m {
		res.Lines = append(res.Lines, Line{Op: Remove, Text: al[i], LeftNo: i + 1})
		res.Removed++
		i++
	}
	for j < n {
		res.Lines = append(res.Lines, Line{Op: Add, Text: bl[j], RightNo: j + 1})
		res.Added++
		j++
	}
	return res
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(s, "\n")
}
