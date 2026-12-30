package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const maxDepth = 200

// parseJSON reads one JSON value into maps, slices, strings, json.Number, bool and nil. Unlike
// encoding/json it refuses a repeated key, bytes that are not UTF-8 and half a surrogate pair, which
// would otherwise be dropped or replaced without a word. Numbers come out in one spelling.
func parseJSON(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("not valid UTF-8")
	}
	if e := unpairedSurrogate(data); e != "" {
		return nil, fmt.Errorf("unpaired surrogate %s", e)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec, 0)
	if err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one JSON value")
	}
	return v, nil
}

// unpairedSurrogate finds an escape such as \ud83d that is only half a character. Every backslash in JSON
// starts an escape, so strings need no parsing.
func unpairedSurrogate(data []byte) string {
	unit := func(i int) rune { // the code unit escaped at i, or -1
		if i+6 > len(data) || data[i] != '\\' || data[i+1] != 'u' {
			return -1
		}
		n, err := strconv.ParseUint(string(data[i+2:i+6]), 16, 16)
		if err != nil {
			return -1
		}
		return rune(n)
	}
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		if r := unit(i); utf16.IsSurrogate(r) {
			if utf16.DecodeRune(r, unit(i+6)) == utf8.RuneError {
				return string(data[i : i+6])
			}
			i += 6
		}
		i++ // the escaped character, which can be a backslash
	}
	return ""
}

func parseValue(dec *json.Decoder, depth int) (any, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("nested more than %d levels deep", maxDepth)
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Number:
		return normalNumber(t), nil
	case json.Delim:
		if t == '[' {
			list := []any{}
			for dec.More() {
				v, err := parseValue(dec, depth+1)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			_, err := dec.Token()
			return list, err
		}
		object := map[string]any{}
		for dec.More() {
			tok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key := tok.(string)
			if _, twice := object[key]; twice {
				return nil, fmt.Errorf("key %q appears twice", key)
			}
			if object[key], err = parseValue(dec, depth+1); err != nil {
				return nil, err
			}
		}
		_, err := dec.Token()
		return object, err
	}
	return tok, nil
}

// normalNumber gives 1.0, 1e0 and 1 one spelling. It works on the text, so no digit is rounded away.
func normalNumber(n json.Number) json.Number {
	s, negative := strings.CutPrefix(n.String(), "-")
	mantissa, exponent := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		var err error
		if exponent, err = strconv.Atoi(s[i+1:]); err != nil {
			return n
		}
		mantissa = s[:i]
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	exponent -= len(fraction)
	short := strings.TrimRight(digits, "0")
	exponent += len(digits) - len(short)
	if short == "" {
		return "0"
	}
	// From here on the spelling depends only on the digits and the exponent, so on the value.
	out := short
	switch point := len(short) + exponent; {
	case exponent > 40 || point < -10:
		out += "e" + strconv.Itoa(exponent)
	case exponent >= 0:
		out += strings.Repeat("0", exponent)
	case point > 0:
		out = short[:point] + "." + short[point:]
	default:
		out = "0." + strings.Repeat("0", -point) + short
	}
	if negative {
		out = "-" + out
	}
	return json.Number(out)
}

// encodeJSON writes v with sorted keys and without HTML escapes; indent "" gives the compact form
// fingerprints are taken over.
func encodeJSON(v any, indent string) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		panic(err) // v is always built from parseJSON's types and plain structs
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

func compact(v any) string { return string(encodeJSON(v, "")) }

// difference is one place where two values differ. A nil side is absent, not JSON null.
type difference struct {
	Where    string
	Expected *string
	Actual   *string
}

func diffValues(where string, expected, actual any) []difference {
	switch e := expected.(type) {
	case map[string]any:
		a, ok := actual.(map[string]any)
		if !ok {
			break
		}
		var out []difference
		for _, k := range sortedKeys(e, a) {
			ev, inE := e[k]
			av, inA := a[k]
			at := where + "/" + pointerKey(k)
			switch {
			case !inA:
				out = append(out, difference{at, side(ev), nil})
			case !inE:
				out = append(out, difference{at, nil, side(av)})
			default:
				out = append(out, diffValues(at, ev, av)...)
			}
		}
		return out
	case []any:
		a, ok := actual.([]any)
		if !ok {
			break
		}
		// Shared ends are skipped, so one inserted line is one difference.
		start := 0
		for start < len(e) && start < len(a) && compact(e[start]) == compact(a[start]) {
			start++
		}
		endE, endA := len(e), len(a)
		for endE > start && endA > start && compact(e[endE-1]) == compact(a[endA-1]) {
			endE, endA = endE-1, endA-1
		}
		var out []difference
		for i := start; i < max(endE, endA); i++ {
			at := where + "/" + strconv.Itoa(i)
			switch {
			case i >= endA:
				out = append(out, difference{at, side(e[i]), nil})
			case i >= endE:
				out = append(out, difference{at, nil, side(a[i])})
			default:
				out = append(out, diffValues(at, e[i], a[i])...)
			}
		}
		return out
	}
	if compact(expected) == compact(actual) {
		return nil
	}
	return []difference{{where, side(expected), side(actual)}}
}

func pointerKey(k string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(k) }

func side(v any) *string {
	s := compact(v)
	return &s
}

func sortedKeys(objects ...map[string]any) []string {
	var keys []string
	for _, o := range objects {
		for k := range o {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return slices.Compact(keys)
}

// replaceAt puts value where the JSON pointer leads and reports whether anything was there.
func replaceAt(root any, pointer string, value any) bool {
	parts := strings.Split(pointer, "/")[1:]
	for i, p := range parts {
		p = strings.NewReplacer("~1", "/", "~0", "~").Replace(p)
		last := i == len(parts)-1
		switch node := root.(type) {
		case map[string]any:
			next, ok := node[p]
			if !ok {
				return false
			}
			if last {
				node[p] = value
			}
			root = next
		case []any:
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 || n >= len(node) || strconv.Itoa(n) != p {
				return false
			}
			next := node[n]
			if last {
				node[n] = value
			}
			root = next
		default:
			return false
		}
	}
	return true
}

// mapStrings applies f to every string in v, keys included, except keys that would collide (renamed).
func mapStrings(v any, f func(string) string) any {
	switch t := v.(type) {
	case string:
		return f(t)
	case []any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = mapStrings(t[i], f)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, to := range renamed(sortedKeys(t), f) {
			out[to] = mapStrings(t[k], f)
		}
		return out
	}
	return v
}

// renamed gives every key its new name, all different, so no member is lost. Of the keys that want one
// name, a key already spelled that way gets it, or else the first; the others keep their own. That can
// take the name of a key settled before, so it repeats until nothing changes: a key goes back only once.
func renamed(keys []string, f func(string) string) map[string]string {
	names := make(map[string]string, len(keys))
	for _, k := range keys {
		names[k] = f(k)
	}
	for settled := false; !settled; {
		settled = true
		owner := make(map[string]string, len(keys))
		for _, k := range keys {
			name := names[k]
			other, taken := owner[name]
			switch {
			case !taken:
				owner[name] = k
				continue
			case name == k:
				owner[name], names[other] = k, other
			default:
				names[k] = k
			}
			settled = false
		}
	}
	return names
}

// eachString calls f for every string in v, keys included, with the pointer to it.
func eachString(where string, v any, f func(where, s string)) {
	switch t := v.(type) {
	case string:
		f(where, t)
	case []any:
		for i := range t {
			eachString(where+"/"+strconv.Itoa(i), t[i], f)
		}
	case map[string]any:
		for _, k := range sortedKeys(t) {
			f(where, k)
			eachString(where+"/"+pointerKey(k), t[k], f)
		}
	}
}
