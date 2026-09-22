package tui

import (
	"sort"
	"strings"
	"unicode"
)

const (
	fuzzyBaseScore        = 10
	fuzzyConsecutiveScale = 12
	fuzzyBoundaryBonus    = 40
	fuzzyGapPenalty       = 3
	fuzzyExactBonus       = 1000
	fuzzyPrefixBonus      = 300
	fuzzySubstringBonus   = 180
)

type fuzzyMatch struct {
	Score     int
	Positions []int
}

type fuzzyField struct {
	Value  string
	Weight int
}

type fuzzyState struct {
	score     int
	run       int
	positions []int
	valid     bool
}

type fuzzyScoreState struct {
	score int
	run   int
	valid bool
}

// fuzzyMatchValue returns the best subsequence alignment for every query token.
// Tokens must all match; their scores and character positions are combined.
func fuzzyMatchValue(value, query string) (fuzzyMatch, bool) {
	query = strings.TrimSpace(query)
	if query == "" {
		return fuzzyMatch{}, true
	}
	combined := fuzzyMatch{}
	seenPositions := map[int]bool{}
	for _, token := range strings.Fields(query) {
		match, ok := fuzzyMatchToken(value, token)
		if !ok {
			return fuzzyMatch{}, false
		}
		combined.Score += match.Score
		for _, position := range match.Positions {
			if !seenPositions[position] {
				seenPositions[position] = true
				combined.Positions = append(combined.Positions, position)
			}
		}
	}
	sort.Ints(combined.Positions)
	return combined, true
}

// fuzzyScoreFields lets separate display/search fields carry different weights.
// Every query token may choose its best field, so a title and an alias can both
// contribute without creating synthetic matches across field boundaries.
func fuzzyScoreFields(query string, fields ...fuzzyField) (int, bool) {
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(tokens) == 0 {
		return 0, true
	}
	bestScores := make([]int, len(tokens))
	matchedTokens := make([]bool, len(tokens))
	var previous, current []fuzzyScoreState
	for _, field := range fields {
		value := strings.TrimSpace(field.Value)
		if value == "" || field.Weight <= 0 {
			continue
		}
		lowerValue := strings.ToLower(value)
		haystack := []rune(lowerValue)
		if cap(previous) < len(haystack) {
			previous = make([]fuzzyScoreState, len(haystack))
			current = make([]fuzzyScoreState, len(haystack))
		} else {
			previous = previous[:len(haystack)]
			current = current[:len(haystack)]
		}
		for index, token := range tokens {
			score, ok := fuzzyScoreTokenRunes(haystack, lowerValue, token, previous, current)
			if !ok {
				continue
			}
			score *= field.Weight
			if !matchedTokens[index] || score > bestScores[index] {
				bestScores[index], matchedTokens[index] = score, true
			}
		}
	}
	total := 0
	for index, matched := range matchedTokens {
		if !matched {
			return 0, false
		}
		total += bestScores[index]
	}
	return total, true
}

func fuzzyMatchToken(value, token string) (fuzzyMatch, bool) {
	return fuzzyMatchTokenInternal(value, token, true)
}

func fuzzyMatchTokenInternal(value, token string, collectPositions bool) (fuzzyMatch, bool) {
	haystack := []rune(strings.ToLower(value))
	needle := []rune(strings.ToLower(strings.TrimSpace(token)))
	if len(needle) == 0 {
		return fuzzyMatch{}, true
	}
	if len(haystack) == 0 || len(needle) > len(haystack) {
		return fuzzyMatch{}, false
	}

	previous := make([]fuzzyState, len(haystack))
	for queryIndex, wanted := range needle {
		current := make([]fuzzyState, len(haystack))
		var bestGap fuzzyState
		bestGapAdjusted := 0
		bestGapValid := false
		for valueIndex, candidate := range haystack {
			// A gapped transition into valueIndex can only come from positions
			// strictly before valueIndex-1. Keep the best adjusted prefix so the
			// dynamic program remains O(query × value).
			if queryIndex > 0 && valueIndex >= 2 {
				state := previous[valueIndex-2]
				adjusted := state.score + fuzzyGapPenalty*(valueIndex-2)
				if state.valid && (!bestGapValid || adjusted > bestGapAdjusted) {
					bestGap, bestGapAdjusted, bestGapValid = state, adjusted, true
				}
			}
			if candidate != wanted {
				continue
			}
			boundary := 0
			if isFuzzyBoundary(haystack, valueIndex) {
				boundary = fuzzyBoundaryBonus
			}
			store := func(state fuzzyState) {
				if !current[valueIndex].valid || state.score > current[valueIndex].score {
					current[valueIndex] = state
				}
			}

			if queryIndex == 0 {
				state := fuzzyState{valid: true, run: 1, score: fuzzyBaseScore + fuzzyConsecutiveScale + boundary - valueIndex}
				if collectPositions {
					state.positions = []int{valueIndex}
				}
				store(state)
				continue
			}
			if valueIndex > 0 && previous[valueIndex-1].valid {
				state := previous[valueIndex-1]
				run := state.run + 1
				increment := fuzzyBaseScore + boundary + fuzzyConsecutiveScale*(run*run-state.run*state.run)
				next := fuzzyState{valid: true, run: run, score: state.score + increment}
				if collectPositions {
					next.positions = appendPosition(state.positions, valueIndex)
				}
				store(next)
			}
			if bestGapValid {
				// bestGap is selected using score+penalty*position, so recover
				// its last position only when positions are requested. In the hot
				// score-only path the adjusted score gives the result directly.
				gapScore := bestGapAdjusted + fuzzyBaseScore + fuzzyConsecutiveScale + boundary - fuzzyGapPenalty*(valueIndex-1)
				next := fuzzyState{valid: true, run: 1, score: gapScore}
				if collectPositions {
					next.positions = appendPosition(bestGap.positions, valueIndex)
				}
				store(next)
			}
		}
		previous = current
	}

	bestState := fuzzyState{}
	found := false
	for _, state := range previous {
		if state.valid && (!found || state.score > bestState.score) {
			bestState, found = state, true
		}
	}
	if !found {
		return fuzzyMatch{}, false
	}

	best := fuzzyMatch{Score: bestState.score, Positions: bestState.positions}
	lowerValue := strings.ToLower(strings.TrimSpace(value))
	lowerToken := strings.ToLower(strings.TrimSpace(token))
	switch {
	case lowerValue == lowerToken:
		best.Score += fuzzyExactBonus
	case strings.HasPrefix(lowerValue, lowerToken):
		best.Score += fuzzyPrefixBonus
	case strings.Contains(lowerValue, lowerToken):
		best.Score += fuzzySubstringBonus
	}
	return best, best.Score > 0
}

func fuzzyScoreTokenRunes(haystack []rune, lowerValue, lowerToken string, previous, current []fuzzyScoreState) (int, bool) {
	needle := []rune(lowerToken)
	if len(needle) == 0 {
		return 0, true
	}
	if len(haystack) == 0 || len(needle) > len(haystack) {
		return 0, false
	}
	clear(previous)
	clear(current)
	for queryIndex, wanted := range needle {
		clear(current)
		bestGapAdjusted := 0
		bestGapValid := false
		for valueIndex, candidate := range haystack {
			if queryIndex > 0 && valueIndex >= 2 {
				state := previous[valueIndex-2]
				adjusted := state.score + fuzzyGapPenalty*(valueIndex-2)
				if state.valid && (!bestGapValid || adjusted > bestGapAdjusted) {
					bestGapAdjusted, bestGapValid = adjusted, true
				}
			}
			if candidate != wanted {
				continue
			}
			boundary := 0
			if isFuzzyBoundary(haystack, valueIndex) {
				boundary = fuzzyBoundaryBonus
			}
			store := func(state fuzzyScoreState) {
				if !current[valueIndex].valid || state.score > current[valueIndex].score {
					current[valueIndex] = state
				}
			}
			if queryIndex == 0 {
				store(fuzzyScoreState{valid: true, run: 1, score: fuzzyBaseScore + fuzzyConsecutiveScale + boundary - valueIndex})
				continue
			}
			if valueIndex > 0 && previous[valueIndex-1].valid {
				state := previous[valueIndex-1]
				run := state.run + 1
				increment := fuzzyBaseScore + boundary + fuzzyConsecutiveScale*(run*run-state.run*state.run)
				store(fuzzyScoreState{valid: true, run: run, score: state.score + increment})
			}
			if bestGapValid {
				gapScore := bestGapAdjusted + fuzzyBaseScore + fuzzyConsecutiveScale + boundary - fuzzyGapPenalty*(valueIndex-1)
				store(fuzzyScoreState{valid: true, run: 1, score: gapScore})
			}
		}
		previous, current = current, previous
	}

	best, found := 0, false
	for _, state := range previous {
		if state.valid && (!found || state.score > best) {
			best, found = state.score, true
		}
	}
	if !found {
		return 0, false
	}
	switch {
	case lowerValue == lowerToken:
		best += fuzzyExactBonus
	case strings.HasPrefix(lowerValue, lowerToken):
		best += fuzzyPrefixBonus
	case strings.Contains(lowerValue, lowerToken):
		best += fuzzySubstringBonus
	}
	return best, best > 0
}

func appendPosition(positions []int, position int) []int {
	out := make([]int, len(positions)+1)
	copy(out, positions)
	out[len(positions)] = position
	return out
}

func isFuzzyBoundary(value []rune, index int) bool {
	if index == 0 {
		return true
	}
	previous := value[index-1]
	return !unicode.IsLetter(previous) && !unicode.IsNumber(previous)
}

func fuzzyContains(haystack, needle string) bool {
	_, ok := fuzzyScoreFields(needle, fuzzyField{Value: haystack, Weight: 1})
	return ok
}
