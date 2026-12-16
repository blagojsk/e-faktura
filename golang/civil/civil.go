// Package civil holds the date and the date-time without a zone that UJP's documents and the gateway's
// requestTimestamp are written in, as Java's LocalDate and LocalDateTime hold them in the Java library.
//
// time.Time always carries a location, and a document date is not an instant: "2026-10-21" is the same date in
// Skopje and anywhere else. The zero Date and the zero DateTime are no value at all, as a Java null is.
package civil

import (
	"errors"
	"fmt"
	"time"
)

// ErrSyntax is wrapped by every error the parsers return.
var ErrSyntax = errors.New("not an ISO-8601 date or date-time")

// Date is a calendar date. The zero Date is undefined.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// DateOf returns the date; it does not check that the date exists. Use [ParseDate] for text.
func DateOf(year int, month time.Month, day int) Date {
	return Date{Year: year, Month: month, Day: day}
}

// DateOfTime is the calendar date of t in t's location.
func DateOfTime(t time.Time) Date {
	y, m, d := t.Date()
	return Date{Year: y, Month: m, Day: d}
}

// ParseDate reads yyyy-MM-dd, as LocalDate.parse does, and refuses a date that does not exist (2026-02-30).
func ParseDate(text string) (Date, error) {
	d, rest, ok := parseDatePrefix(text)
	if !ok || rest != "" {
		return Date{}, fmt.Errorf("%w: %q is not yyyy-MM-dd", ErrSyntax, text)
	}
	return d, nil
}

func parseDatePrefix(text string) (Date, string, bool) {
	if len(text) < 10 || text[4] != '-' || text[7] != '-' {
		return Date{}, "", false
	}
	year, ok1 := digits(text[0:4])
	month, ok2 := digits(text[5:7])
	day, ok3 := digits(text[8:10])
	if !ok1 || !ok2 || !ok3 || month < 1 || month > 12 || day < 1 || day > daysIn(year, time.Month(month)) {
		return Date{}, "", false
	}
	return Date{Year: year, Month: time.Month(month), Day: day}, text[10:], true
}

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func digits(s string) (int, bool) {
	value := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		value = value*10 + int(s[i]-'0')
	}
	return value, true
}

// IsZero reports whether d is the undefined zero Date.
func (d Date) IsZero() bool {
	return d == Date{}
}

// String writes yyyy-MM-dd, as LocalDate.toString does for the years 0000 to 9999.
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

func (d Date) in(loc *time.Location) time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, loc)
}

// Before reports whether d is earlier than other.
func (d Date) Before(other Date) bool {
	return d.in(time.UTC).Before(other.in(time.UTC))
}

// After reports whether d is later than other.
func (d Date) After(other Date) bool {
	return other.Before(d)
}

// AddDays returns the date n days later (earlier for a negative n).
func (d Date) AddDays(n int) Date {
	return DateOfTime(d.in(time.UTC).AddDate(0, 0, n))
}

// DateTime is a date and a time of day without a zone, to the nanosecond. The zero DateTime is undefined.
type DateTime struct {
	Date       Date
	Hour       int
	Minute     int
	Second     int
	Nanosecond int
}

// DateTimeOf returns the date-time.
func DateTimeOf(date Date, hour, minute, second, nanosecond int) DateTime {
	return DateTime{Date: date, Hour: hour, Minute: minute, Second: second, Nanosecond: nanosecond}
}

// DateTimeOfTime is the wall-clock date and time of t in t's location.
func DateTimeOfTime(t time.Time) DateTime {
	return DateTime{Date: DateOfTime(t), Hour: t.Hour(), Minute: t.Minute(), Second: t.Second(),
		Nanosecond: t.Nanosecond()}
}

// ParseDateTime reads ISO-8601's yyyy-MM-ddTHH:mm[:ss[.fraction]], as LocalDateTime.parse does: the seconds are
// optional, and the fraction has one to nine digits.
func ParseDateTime(text string) (DateTime, error) {
	fail := func() (DateTime, error) {
		return DateTime{}, fmt.Errorf("%w: %q is not yyyy-MM-ddTHH:mm:ss", ErrSyntax, text)
	}
	date, rest, ok := parseDatePrefix(text)
	if !ok || len(rest) < 6 || rest[0] != 'T' || rest[3] != ':' {
		return fail()
	}
	hour, ok1 := digits(rest[1:3])
	minute, ok2 := digits(rest[4:6])
	if !ok1 || !ok2 || hour > 23 || minute > 59 {
		return fail()
	}
	rest = rest[6:]
	second, nano := 0, 0
	if rest != "" {
		if len(rest) < 3 || rest[0] != ':' {
			return fail()
		}
		s, ok := digits(rest[1:3])
		if !ok || s > 59 {
			return fail()
		}
		second = s
		rest = rest[3:]
		if rest != "" {
			fraction := rest[1:]
			if rest[0] != '.' || len(fraction) < 1 || len(fraction) > 9 {
				return fail()
			}
			f, ok := digits(fraction)
			if !ok {
				return fail()
			}
			for i := len(fraction); i < 9; i++ {
				f *= 10
			}
			nano = f
		}
	}
	return DateTime{Date: date, Hour: hour, Minute: minute, Second: second, Nanosecond: nano}, nil
}

// MustParseDateTime is [ParseDateTime] for a literal known to be valid; it panics otherwise.
func MustParseDateTime(text string) DateTime {
	dt, err := ParseDateTime(text)
	if err != nil {
		panic(err)
	}
	return dt
}

// MustParseDate is [ParseDate] for a literal known to be valid; it panics otherwise.
func MustParseDate(text string) Date {
	d, err := ParseDate(text)
	if err != nil {
		panic(err)
	}
	return d
}

// IsZero reports whether dt is the undefined zero DateTime.
func (dt DateTime) IsZero() bool {
	return dt == DateTime{}
}

// TruncateToSeconds drops the fraction of a second.
func (dt DateTime) TruncateToSeconds() DateTime {
	dt.Nanosecond = 0
	return dt
}

// In returns the instant dt names in loc.
func (dt DateTime) In(loc *time.Location) time.Time {
	return time.Date(dt.Date.Year, dt.Date.Month, dt.Date.Day, dt.Hour, dt.Minute, dt.Second, dt.Nanosecond, loc)
}

// Before reports whether dt is earlier than other.
func (dt DateTime) Before(other DateTime) bool {
	return dt.In(time.UTC).Before(other.In(time.UTC))
}

// Format writes yyyy-MM-ddTHH:mm:ss, the form of the gateway's requestTimestamp, dropping any fraction.
func (dt DateTime) Format() string {
	return fmt.Sprintf("%sT%02d:%02d:%02d", dt.Date, dt.Hour, dt.Minute, dt.Second)
}

// String writes ISO-8601 as LocalDateTime.toString does: the seconds left out when they and the fraction are
// zero, and a fraction in groups of three digits.
func (dt DateTime) String() string {
	s := fmt.Sprintf("%sT%02d:%02d", dt.Date, dt.Hour, dt.Minute)
	if dt.Second == 0 && dt.Nanosecond == 0 {
		return s
	}
	return s + fmt.Sprintf(":%02d", dt.Second) + fraction(dt.Nanosecond)
}

// ISO writes yyyy-MM-ddTHH:mm:ss with a fraction only when there is one, as DateTimeFormatter.ISO_LOCAL_DATE_TIME
// formats.
func (dt DateTime) ISO() string {
	return dt.Format() + trimmedFraction(dt.Nanosecond)
}

func fraction(nano int) string {
	switch {
	case nano == 0:
		return ""
	case nano%1_000_000 == 0:
		return fmt.Sprintf(".%03d", nano/1_000_000)
	case nano%1_000 == 0:
		return fmt.Sprintf(".%06d", nano/1_000)
	default:
		return fmt.Sprintf(".%09d", nano)
	}
}

func trimmedFraction(nano int) string {
	if nano == 0 {
		return ""
	}
	s := fmt.Sprintf("%09d", nano)
	for s[len(s)-1] == '0' {
		s = s[:len(s)-1]
	}
	return "." + s
}

// FormatInstant writes t in UTC as Java's Instant.toString does: 2026-10-27T21:49:39Z, with a fraction of three,
// six or nine digits when there is one.
func FormatInstant(t time.Time) string {
	u := t.UTC()
	return DateTimeOfTime(u).Format() + fraction(u.Nanosecond()) + "Z"
}

// ParseInstant reads an ISO-8601 instant with an offset, as Instant.parse does: 2026-01-05T08:26:07.846Z or
// 2026-01-05T09:26:07+01:00.
func ParseInstant(text string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q is not an instant", ErrSyntax, text)
	}
	return t, nil
}
