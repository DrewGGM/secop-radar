package ingest

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// bogota is the zone of the source's floating timestamps. Colombia has had no
// daylight saving time since 1993, so a fixed offset is exact and needs no
// tzdata in the container.
var bogota = time.FixedZone("COT", -5*60*60)

const floatingLayout = "2006-01-02T15:04:05"

// sourceRow reads typed values out of a decoded SODA row, where every value
// is a string, a json.Number or, for url columns, an object.
type sourceRow map[string]any

// text drops NUL bytes, which PostgreSQL text cannot hold.
func (r sourceRow) text(col string) string {
	var s string
	switch v := r[col].(type) {
	case string:
		s = v
	case json.Number:
		s = v.String()
	}
	return strings.ReplaceAll(s, "\x00", "")
}

func (r sourceRow) number(col string, errs []error) (*float64, []error) {
	s := r.text(col)
	if s == "" {
		return nil, errs
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return nil, append(errs, fmt.Errorf("column %s is not a number", col))
	}
	return &f, errs
}

func (r sourceRow) integer(col string, errs []error) (*int, []error) {
	f, errs := r.number(col, errs)
	if f == nil {
		return nil, errs
	}
	if *f != math.Trunc(*f) || math.Abs(*f) > math.MaxInt32 {
		return nil, append(errs, fmt.Errorf("column %s is not an integer", col))
	}
	n := int(*f)
	return &n, errs
}

func (r sourceRow) yesNo(col string, errs []error) (*bool, []error) {
	var b bool
	switch strings.ToLower(r.text(col)) {
	case "":
		return nil, errs
	case "si", "sí":
		b = true
	case "no":
		b = false
	default:
		return nil, append(errs, fmt.Errorf("column %s is neither Si nor No", col))
	}
	return &b, errs
}

func (r sourceRow) date(col string, errs []error) (*time.Time, []error) {
	s := r.text(col)
	if s == "" {
		return nil, errs
	}
	t, err := time.ParseInLocation(floatingLayout, s, bogota)
	if err != nil {
		return nil, append(errs, fmt.Errorf("column %s is not a floating timestamp", col))
	}
	return &t, errs
}

// url keeps only absolute http(s) links: the value ends up in an href, and a
// javascript: or relative URL from the source must never reach the page.
func (r sourceRow) url(col string) string {
	obj, _ := r[col].(map[string]any)
	s, _ := obj["url"].(string)
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return s
}
