package dotsync

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type matchBlock struct {
	i, j, k int
}

type diffOpcode struct {
	tag            string
	i1, i2, j1, j2 int
}

type sequenceMatcher struct {
	a    []string
	b    []string
	b2j  map[string][]int
	blks []matchBlock
}

func newSequenceMatcher(a, b []string) *sequenceMatcher {
	sm := &sequenceMatcher{a: a, b: b, b2j: make(map[string][]int)}
	for i, elt := range b {
		sm.b2j[elt] = append(sm.b2j[elt], i)
	}
	if n := len(b); n >= 200 {
		ntest := n/100 + 1
		for elt, idxs := range sm.b2j {
			if len(idxs) > ntest {
				delete(sm.b2j, elt)
			}
		}
	}
	return sm
}

func (sm *sequenceMatcher) findLongestMatch(alo, ahi, blo,
	bhi int) matchBlock {
	besti, bestj, bestsize := alo, blo, 0
	prev := make([]int, len(sm.b))
	cur := make([]int, len(sm.b))
	for i := alo; i < ahi; i++ {
		clear(cur)
		for _, j := range sm.b2j[sm.a[i]] {
			if j < blo {
				continue
			}
			if j >= bhi {
				break
			}
			k := 1
			if j > 0 {
				k += prev[j-1]
			}
			cur[j] = k
			if k > bestsize {
				besti = i - k + 1
				bestj = j - k + 1
				bestsize = k
			}
		}
		prev, cur = cur, prev
	}
	for besti > alo && bestj > blo &&
		sm.a[besti-1] == sm.b[bestj-1] {
		besti--
		bestj--
		bestsize++
	}
	for besti+bestsize < ahi && bestj+bestsize < bhi &&
		sm.a[besti+bestsize] == sm.b[bestj+bestsize] {
		bestsize++
	}
	return matchBlock{besti, bestj, bestsize}
}

func (sm *sequenceMatcher) matchingBlocks() []matchBlock {
	if sm.blks != nil {
		return sm.blks
	}
	la, lb := len(sm.a), len(sm.b)
	type span struct{ alo, ahi, blo, bhi int }
	queue := []span{{0, la, 0, lb}}
	var blocks []matchBlock
	for len(queue) > 0 {
		sp := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		m := sm.findLongestMatch(sp.alo, sp.ahi, sp.blo, sp.bhi)
		if m.k > 0 {
			blocks = append(blocks, m)
			if sp.alo < m.i && sp.blo < m.j {
				queue = append(queue,
					span{sp.alo, m.i, sp.blo, m.j})
			}
			if m.i+m.k < sp.ahi && m.j+m.k < sp.bhi {
				queue = append(queue, span{
					m.i + m.k, sp.ahi, m.j + m.k, sp.bhi,
				})
			}
		}
	}
	sort.Slice(blocks, func(x, y int) bool {
		a, b := blocks[x], blocks[y]
		if a.i != b.i {
			return a.i < b.i
		}
		if a.j != b.j {
			return a.j < b.j
		}
		return a.k < b.k
	})
	i1, j1, k1 := 0, 0, 0
	var merged []matchBlock
	for _, b := range blocks {
		if i1+k1 == b.i && j1+k1 == b.j {
			k1 += b.k
		} else {
			if k1 != 0 {
				merged = append(merged, matchBlock{i1, j1, k1})
			}
			i1, j1, k1 = b.i, b.j, b.k
		}
	}
	if k1 != 0 {
		merged = append(merged, matchBlock{i1, j1, k1})
	}
	merged = append(merged, matchBlock{la, lb, 0})
	sm.blks = merged
	return sm.blks
}

func (sm *sequenceMatcher) opcodes() []diffOpcode {
	i, j := 0, 0
	var answer []diffOpcode
	for _, m := range sm.matchingBlocks() {
		tag := ""
		if i < m.i && j < m.j {
			tag = "replace"
		} else if i < m.i {
			tag = "delete"
		} else if j < m.j {
			tag = "insert"
		}
		if tag != "" {
			answer = append(answer, diffOpcode{
				tag: tag, i1: i, i2: m.i, j1: j, j2: m.j,
			})
		}
		i, j = m.i+m.k, m.j+m.k
		if m.k != 0 {
			answer = append(answer, diffOpcode{
				tag: "equal", i1: m.i, i2: i, j1: m.j, j2: j,
			})
		}
	}
	return answer
}

func groupedOpcodes(codes []diffOpcode, n int) [][]diffOpcode {
	if len(codes) == 0 {
		codes = []diffOpcode{{tag: "equal", i2: 1, j2: 1}}
	}
	if codes[0].tag == "equal" {
		c := &codes[0]
		if c.i2-n > c.i1 {
			c.i1 = c.i2 - n
		}
		if c.j2-n > c.j1 {
			c.j1 = c.j2 - n
		}
	}
	if codes[len(codes)-1].tag == "equal" {
		c := &codes[len(codes)-1]
		if c.i1+n < c.i2 {
			c.i2 = c.i1 + n
		}
		if c.j1+n < c.j2 {
			c.j2 = c.j1 + n
		}
	}
	nn := n + n
	var groups [][]diffOpcode
	var group []diffOpcode
	for _, c := range codes {
		if c.tag == "equal" && c.i2-c.i1 > nn {
			short := c
			if short.i1+n < short.i2 {
				short.i2 = short.i1 + n
			}
			if short.j1+n < short.j2 {
				short.j2 = short.j1 + n
			}
			group = append(group, short)
			groups = append(groups, group)
			group = nil
			if c.i2-n > c.i1 {
				c.i1 = c.i2 - n
			}
			if c.j2-n > c.j1 {
				c.j1 = c.j2 - n
			}
		}
		group = append(group, c)
	}
	if len(group) > 0 &&
		!(len(group) == 1 && group[0].tag == "equal") {
		groups = append(groups, group)
	}
	return groups
}

func formatRange(start, count int) string {
	beginning := start + 1
	if count == 1 {
		return strconv.Itoa(beginning)
	}
	if count == 0 {
		beginning--
	}
	return fmt.Sprintf("%d,%d", beginning, count)
}

func unifiedDiff(fromLines, toLines []string, fromName, toName string) string {
	sm := newSequenceMatcher(fromLines, toLines)
	groups := groupedOpcodes(sm.opcodes(), 3)
	if len(groups) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("--- " + fromName + "\n")
	b.WriteString("+++ " + toName + "\n")
	writeLine := func(prefix byte, line string) {
		b.WriteByte(prefix)
		b.WriteString(line)
		if !strings.HasSuffix(line, "\n") {
			b.WriteByte('\n')
		}
	}
	for _, group := range groups {
		first, last := group[0], group[len(group)-1]
		oldRange := formatRange(first.i1, last.i2-first.i1)
		newRange := formatRange(first.j1, last.j2-first.j1)
		fmt.Fprintf(&b, "@@ -%s +%s @@\n", oldRange, newRange)
		for _, c := range group {
			switch c.tag {
			case "equal":
				for _, line := range fromLines[c.i1:c.i2] {
					writeLine(' ', line)
				}
			case "replace", "delete":
				for _, line := range fromLines[c.i1:c.i2] {
					writeLine('-', line)
				}
			}
			if c.tag == "replace" || c.tag == "insert" {
				for _, line := range toLines[c.j1:c.j2] {
					writeLine('+', line)
				}
			}
		}
	}
	return b.String()
}

func decodeUTF8Replace(data []byte) string {
	var b strings.Builder
	i := 0
	for i < len(data) {
		c := data[i]
		if c < 0x80 {
			b.WriteByte(c)
			i++
			continue
		}
		var need int
		var lo, hi byte
		switch {
		case c >= 0xc2 && c <= 0xdf:
			need, lo, hi = 2, 0x80, 0xbf
		case c == 0xe0:
			need, lo, hi = 3, 0xa0, 0xbf
		case c >= 0xe1 && c <= 0xec:
			need, lo, hi = 3, 0x80, 0xbf
		case c == 0xed:
			need, lo, hi = 3, 0x80, 0x9f
		case c >= 0xee && c <= 0xef:
			need, lo, hi = 3, 0x80, 0xbf
		case c == 0xf0:
			need, lo, hi = 4, 0x90, 0xbf
		case c >= 0xf1 && c <= 0xf3:
			need, lo, hi = 4, 0x80, 0xbf
		case c == 0xf4:
			need, lo, hi = 4, 0x80, 0x8f
		default:
			b.WriteRune(utf8.RuneError)
			i++
			continue
		}
		if i+1 >= len(data) || data[i+1] < lo ||
			data[i+1] > hi {
			b.WriteRune(utf8.RuneError)
			i++
			continue
		}
		end := i + 2
		for end < i+need && end < len(data) &&
			data[end] >= 0x80 && data[end] <= 0xbf {
			end++
		}
		if end == i+need {
			b.Write(data[i:end])
			i = end
			continue
		}
		b.WriteRune(utf8.RuneError)
		i = end
	}
	return b.String()
}

func readDiffLines(path string) ([]string, bool, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	text := universalNewlines(decodeUTF8Replace(data))
	return splitLinesKeepEnds(text), true, nil
}

func showDiff(a *app, src, dst string) error {
	fromLines, fromFile, err := readDiffLines(dst)
	if err != nil {
		return err
	}
	toLines, toFile, err := readDiffLines(src)
	if err != nil {
		return err
	}
	diff := unifiedDiff(fromLines, toLines, dst, src)
	if diff != "" {
		if _, err := io.WriteString(a.out, diff); err != nil {
			return err
		}
	}
	if fromFile && toFile && isFile(src) && isFile(dst) {
		srcBytes, err1 := os.ReadFile(src)
		dstBytes, err2 := os.ReadFile(dst)
		if err1 == nil && err2 == nil &&
			string(srcBytes) == string(dstBytes) {
			fmt.Fprintf(a.out, "%s: executable bit differs\n", dst)
		}
	}
	return nil
}
