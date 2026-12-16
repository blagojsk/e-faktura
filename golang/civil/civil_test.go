package civil_test

import (
	"errors"
	"testing"
	"time"

	"github.com/blagojsk/e-faktura/golang/civil"
)

// The expected values are the output of java.time: LocalDate.parse(..).toString(), LocalDateTime.parse(..)
// .toString(), DateTimeFormatter.ISO_LOCAL_DATE_TIME, Instant.toString() and Instant.parse.

func TestGo_parseDateReadsYyyyMmDd(t *testing.T) {
	cases := []struct {
		text string
		want civil.Date
	}{
		{"2026-10-27", civil.DateOf(2026, time.October, 27)},
		{"2026-01-01", civil.DateOf(2026, time.January, 1)},
		{"2026-12-31", civil.DateOf(2026, time.December, 31)},
		{"2024-02-29", civil.DateOf(2024, time.February, 29)},
		{"2000-02-29", civil.DateOf(2000, time.February, 29)},
		{"2026-04-30", civil.DateOf(2026, time.April, 30)},
		{"0001-01-01", civil.DateOf(1, time.January, 1)},
		{"9999-12-31", civil.DateOf(9999, time.December, 31)},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			got, err := civil.ParseDate(c.text)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("ParseDate(%q) = %+v, want %+v", c.text, got, c.want)
			}
			if got.String() != c.text {
				t.Errorf("String = %q, want %q", got.String(), c.text)
			}
			if got.IsZero() {
				t.Error("a parsed date is not the zero Date")
			}
		})
	}
}

func TestGo_parseDateRefusesWhatLocalDateParseRefuses(t *testing.T) {
	bad := []string{
		"", "2026", "2026-10", "2026-10-2", "2026-1-05", "26-10-27", "02026-10-27", "2026-10-270", "2026-10-27 ",
		" 2026-10-27", "2026-10-27T10:00", "2026/10/27", "2026.10.27", "20261027", "27-10-2026", "2026-10-27Z",
		"2026-10-2x", "202x-10-27", "2026-1a-27", "+2026-10-27", "-2026-10-27",
		// dates that do not exist
		"2026-02-30", "2026-02-29", "2100-02-29", "2026-04-31", "2026-06-31", "2026-02-31", "2026-13-01",
		"2026-00-10", "2026-01-00", "2026-01-32", "2026-10-99",
	}
	for _, text := range bad {
		t.Run(text, func(t *testing.T) {
			d, err := civil.ParseDate(text)
			if err == nil {
				t.Fatalf("ParseDate(%q) = %+v, want a refusal", text, d)
			}
			if !errors.Is(err, civil.ErrSyntax) {
				t.Errorf("error %v does not wrap ErrSyntax", err)
			}
			if !d.IsZero() {
				t.Errorf("a refused parse returned %+v", d)
			}
		})
	}
}

func TestGo_mustParseDatePanicsOnABadLiteral(t *testing.T) {
	if got := civil.MustParseDate("2026-10-27"); got != civil.DateOf(2026, time.October, 27) {
		t.Errorf("got %+v", got)
	}
	defer func() {
		if err, ok := recover().(error); !ok || !errors.Is(err, civil.ErrSyntax) {
			t.Errorf("recovered %v, want an ErrSyntax error", err)
		}
	}()
	civil.MustParseDate("2026-02-30")
}

func TestGo_theZeroDateIsUndefinedAndTheZeroDateTimeToo(t *testing.T) {
	if !(civil.Date{}).IsZero() || !(civil.DateTime{}).IsZero() {
		t.Error("the zero values must report IsZero")
	}
	if civil.DateOf(2026, time.January, 1).IsZero() {
		t.Error("a real date is not zero")
	}
	if civil.MustParseDateTime("0000-01-01T00:00").IsZero() {
		t.Error("midnight of a real date is not the zero DateTime")
	}
}

func TestGo_dateConstructorsReadTheCalendarDateInTheTimesLocation(t *testing.T) {
	zone := time.FixedZone("UTC+14", 14*3600)
	instant := time.Date(2026, time.October, 27, 23, 30, 0, 0, time.UTC)
	if got := civil.DateOfTime(instant); got != civil.DateOf(2026, time.October, 27) {
		t.Errorf("DateOfTime(utc) = %v", got)
	}
	if got := civil.DateOfTime(instant.In(zone)); got != civil.DateOf(2026, time.October, 28) {
		t.Errorf("DateOfTime(in UTC+14) = %v, want the date in the time's own location", got)
	}
}

func TestGo_beforeAndAfterAreStrict(t *testing.T) {
	a, b := civil.MustParseDate("2026-10-27"), civil.MustParseDate("2026-10-28")
	if !a.Before(b) || a.After(b) {
		t.Error("27th must be before 28th")
	}
	if b.Before(a) || !b.After(a) {
		t.Error("28th must be after 27th")
	}
	if a.Before(a) || a.After(a) {
		t.Error("a date is neither before nor after itself")
	}
	if !civil.MustParseDate("2025-12-31").Before(civil.MustParseDate("2026-01-01")) {
		t.Error("the year decides before the month")
	}
	if !civil.MustParseDate("2026-02-01").After(civil.MustParseDate("2026-01-31")) {
		t.Error("the month decides before the day")
	}
}

func TestGo_addDays(t *testing.T) {
	cases := []struct {
		from string
		n    int
		want string
	}{
		{"2026-10-27", 0, "2026-10-27"},
		{"2026-10-27", 1, "2026-10-28"},
		{"2026-10-27", -1, "2026-10-26"},
		{"2026-01-31", 1, "2026-02-01"},
		{"2026-12-31", 1, "2027-01-01"},
		{"2027-01-01", -1, "2026-12-31"},
		{"2026-03-01", -1, "2026-02-28"},
		{"2024-03-01", -1, "2024-02-29"},
		{"2024-02-28", 1, "2024-02-29"},
		{"2024-02-28", 2, "2024-03-01"},
		{"2026-01-01", 365, "2027-01-01"},
		{"2024-01-01", 366, "2025-01-01"},
		{"2026-10-27", 30, "2026-11-26"},
		{"2026-10-27", -300, "2025-12-31"},
	}
	for _, c := range cases {
		if got := civil.MustParseDate(c.from).AddDays(c.n); got.String() != c.want {
			t.Errorf("%s.AddDays(%d) = %s, want %s", c.from, c.n, got, c.want)
		}
	}
}

func TestGo_parseDateTimeReadsOptionalSecondsAndAFractionOfOneToNineDigits(t *testing.T) {
	cases := []struct {
		text   string
		want   civil.DateTime
		str    string // LocalDateTime.toString()
		format string // yyyy-MM-ddTHH:mm:ss
		iso    string // DateTimeFormatter.ISO_LOCAL_DATE_TIME
	}{
		{"2026-10-27T23:49", dt(2026, 10, 27, 23, 49, 0, 0),
			"2026-10-27T23:49", "2026-10-27T23:49:00", "2026-10-27T23:49:00"},
		{"2026-10-27T23:49:00", dt(2026, 10, 27, 23, 49, 0, 0),
			"2026-10-27T23:49", "2026-10-27T23:49:00", "2026-10-27T23:49:00"},
		{"2026-10-27T23:49:07", dt(2026, 10, 27, 23, 49, 7, 0),
			"2026-10-27T23:49:07", "2026-10-27T23:49:07", "2026-10-27T23:49:07"},
		{"2026-10-27T00:00:00.000", dt(2026, 10, 27, 0, 0, 0, 0),
			"2026-10-27T00:00", "2026-10-27T00:00:00", "2026-10-27T00:00:00"},
		{"2026-10-27T23:49:07.5", dt(2026, 10, 27, 23, 49, 7, 500_000_000),
			"2026-10-27T23:49:07.500", "2026-10-27T23:49:07", "2026-10-27T23:49:07.5"},
		{"2026-10-27T23:49:07.12", dt(2026, 10, 27, 23, 49, 7, 120_000_000),
			"2026-10-27T23:49:07.120", "2026-10-27T23:49:07", "2026-10-27T23:49:07.12"},
		{"2026-10-27T23:49:07.846", dt(2026, 10, 27, 23, 49, 7, 846_000_000),
			"2026-10-27T23:49:07.846", "2026-10-27T23:49:07", "2026-10-27T23:49:07.846"},
		{"2026-10-27T23:49:07.1234", dt(2026, 10, 27, 23, 49, 7, 123_400_000),
			"2026-10-27T23:49:07.123400", "2026-10-27T23:49:07", "2026-10-27T23:49:07.1234"},
		{"2026-10-27T23:49:07.123456", dt(2026, 10, 27, 23, 49, 7, 123_456_000),
			"2026-10-27T23:49:07.123456", "2026-10-27T23:49:07", "2026-10-27T23:49:07.123456"},
		{"2026-10-27T23:49:07.1234567", dt(2026, 10, 27, 23, 49, 7, 123_456_700),
			"2026-10-27T23:49:07.123456700", "2026-10-27T23:49:07", "2026-10-27T23:49:07.1234567"},
		{"2026-10-27T23:49:07.123456789", dt(2026, 10, 27, 23, 49, 7, 123_456_789),
			"2026-10-27T23:49:07.123456789", "2026-10-27T23:49:07", "2026-10-27T23:49:07.123456789"},
		{"2026-10-27T23:49:07.000000001", dt(2026, 10, 27, 23, 49, 7, 1),
			"2026-10-27T23:49:07.000000001", "2026-10-27T23:49:07", "2026-10-27T23:49:07.000000001"},
		{"2026-10-27T23:59:59.999999999", dt(2026, 10, 27, 23, 59, 59, 999_999_999),
			"2026-10-27T23:59:59.999999999", "2026-10-27T23:59:59", "2026-10-27T23:59:59.999999999"},
		{"2026-01-05T08:26:07.846", dt(2026, 1, 5, 8, 26, 7, 846_000_000),
			"2026-01-05T08:26:07.846", "2026-01-05T08:26:07", "2026-01-05T08:26:07.846"},
		// zero seconds and a fraction: the seconds are written because the fraction is
		{"2026-10-27T23:49:00.5", dt(2026, 10, 27, 23, 49, 0, 500_000_000),
			"2026-10-27T23:49:00.500", "2026-10-27T23:49:00", "2026-10-27T23:49:00.5"},
		{"2026-10-27T00:00", dt(2026, 10, 27, 0, 0, 0, 0),
			"2026-10-27T00:00", "2026-10-27T00:00:00", "2026-10-27T00:00:00"},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			got, err := civil.ParseDateTime(c.text)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("ParseDateTime(%q) = %+v, want %+v", c.text, got, c.want)
			}
			if got.String() != c.str {
				t.Errorf("String = %q, want %q", got.String(), c.str)
			}
			if got.Format() != c.format {
				t.Errorf("Format = %q, want %q", got.Format(), c.format)
			}
			if got.ISO() != c.iso {
				t.Errorf("ISO = %q, want %q", got.ISO(), c.iso)
			}
			if civil.MustParseDateTime(c.text) != got {
				t.Error("MustParseDateTime differs from ParseDateTime")
			}
			// String is a form ParseDateTime reads back.
			if back, err := civil.ParseDateTime(got.String()); err != nil || back != got {
				t.Errorf("String %q did not round-trip: %+v, %v", got.String(), back, err)
			}
			if got.IsZero() {
				t.Error("a parsed date-time is not the zero DateTime")
			}
		})
	}
}

func dt(year int, month time.Month, day, hour, minute, second, nano int) civil.DateTime {
	return civil.DateTimeOf(civil.DateOf(year, month, day), hour, minute, second, nano)
}

func TestGo_parseDateTimeRefusesWhatLocalDateTimeParseRefuses(t *testing.T) {
	bad := []string{
		"", "2026-10-27", "2026-10-27T", "2026-10-27T23", "2026-10-27T2:49", "2026-10-27T23:4",
		"2026-10-27 23:49", "2026-10-27t23:49", "2026-10-27T23-49", "2026-10-27T23:49:", "2026-10-27T23:49:0",
		"2026-10-27T23:49:07:00", "2026-10-27T23:49:07,5", "2026-10-27T23:49:07.1234567890",
		"2026-10-27T23:49:07Z", "2026-10-27T23:49Z", "2026-10-27T23:49:07+01:00", "2026-10-27T23:49:07 ",
		" 2026-10-27T23:49", "2026-10-27T23:49:07.5x", "2026-10-27T23:49:07.x", "2026-10-27T23:49:xx",
		"2026-10-27T24:00", "2026-10-27T25:00", "2026-10-27T23:60", "2026-10-27T23:49:60",
		"2026-10-27T-1:00", "2026-10-27T23:49:07:", "2026-10-27T23:49.5",
		// the date part is checked as ParseDate checks it
		"2026-02-30T10:00", "2026-13-01T10:00", "26-10-27T10:00", "2026-10-2T23:49:07",
	}
	for _, text := range bad {
		t.Run(text, func(t *testing.T) {
			got, err := civil.ParseDateTime(text)
			if err == nil {
				t.Fatalf("ParseDateTime(%q) = %+v, want a refusal", text, got)
			}
			if !errors.Is(err, civil.ErrSyntax) {
				t.Errorf("error %v does not wrap ErrSyntax", err)
			}
			if !got.IsZero() {
				t.Errorf("a refused parse returned %+v", got)
			}
		})
	}
}

func TestGo_mustParseDateTimePanicsOnABadLiteral(t *testing.T) {
	defer func() {
		if err, ok := recover().(error); !ok || !errors.Is(err, civil.ErrSyntax) {
			t.Errorf("recovered %v, want an ErrSyntax error", err)
		}
	}()
	civil.MustParseDateTime("2026-10-27T24:00")
}

func TestGo_dateTimeKeepsItsFieldsAndDropsTheLocation(t *testing.T) {
	zone := time.FixedZone("UTC+2", 2*3600)
	instant := time.Date(2026, time.October, 27, 23, 49, 7, 846_000_000, zone)
	got := civil.DateTimeOfTime(instant)
	if want := dt(2026, 10, 27, 23, 49, 7, 846_000_000); got != want {
		t.Errorf("DateTimeOfTime = %+v, want %+v (the wall clock of the time's own location)", got, want)
	}
	if got := civil.DateTimeOfTime(instant.UTC()); got != dt(2026, 10, 27, 21, 49, 7, 846_000_000) {
		t.Errorf("DateTimeOfTime(utc) = %+v", got)
	}
}

func TestGo_truncateToSecondsDropsOnlyTheFraction(t *testing.T) {
	got := civil.MustParseDateTime("2026-10-27T23:49:07.846123456").TruncateToSeconds()
	if got != civil.MustParseDateTime("2026-10-27T23:49:07") {
		t.Errorf("got %+v", got)
	}
	whole := civil.MustParseDateTime("2026-10-27T23:49")
	if whole.TruncateToSeconds() != whole {
		t.Error("a date-time without a fraction is unchanged")
	}
	// The receiver is a value: truncating a copy leaves the original alone.
	original := civil.MustParseDateTime("2026-10-27T23:49:07.5")
	_ = original.TruncateToSeconds()
	if original.Nanosecond != 500_000_000 {
		t.Error("TruncateToSeconds changed its receiver")
	}
}

func TestGo_dateTimeInNamesTheInstantInALocation(t *testing.T) {
	skopje := time.FixedZone("CEST", 2*3600)
	d := civil.MustParseDateTime("2026-10-27T23:49:07.846")

	inUTC := d.In(time.UTC)
	if inUTC.Location() != time.UTC || civil.FormatInstant(inUTC) != "2026-10-27T23:49:07.846Z" {
		t.Errorf("In(UTC) = %v", inUTC)
	}
	inSkopje := d.In(skopje)
	if got := civil.FormatInstant(inSkopje); got != "2026-10-27T21:49:07.846Z" {
		t.Errorf("In(+02:00) formatted as an instant = %s, want 2026-10-27T21:49:07.846Z", got)
	}
	if !inSkopje.Before(inUTC) {
		t.Error("23:49 at +02:00 is earlier than 23:49 UTC")
	}
	if got := civil.DateTimeOfTime(inSkopje); got != d {
		t.Errorf("DateTimeOfTime(In(loc)) = %+v, want the date-time back", got)
	}
}

func TestGo_dateTimeBeforeIsStrictAndOrdersByTheFraction(t *testing.T) {
	a := civil.MustParseDateTime("2026-10-27T23:49:07")
	b := civil.MustParseDateTime("2026-10-27T23:49:07.000000001")
	if !a.Before(b) || b.Before(a) || a.Before(a) {
		t.Error("ordering by the nanosecond is wrong")
	}
	if !civil.MustParseDateTime("2026-10-27T23:59").Before(civil.MustParseDateTime("2026-10-28T00:00")) {
		t.Error("a later day is later whatever the time of day")
	}
	if !civil.MustParseDateTime("2026-10-27T09:00").Before(civil.MustParseDateTime("2026-10-27T10:00")) {
		t.Error("the hour orders within a day")
	}
}

func TestGo_formatInstantWritesUtcWithAFractionOfThreeSixOrNineDigits(t *testing.T) {
	zone := time.FixedZone("UTC+1", 3600)
	cases := []struct {
		name string
		t    time.Time
		want string
	}{
		// Instant.ofEpochSecond(0, 840_000_000).toString()
		{"epoch plus 840 ms", time.Unix(0, 840_000_000), "1970-01-01T00:00:00.840Z"},
		{"the epoch", time.Unix(0, 0), "1970-01-01T00:00:00Z"},
		{"one second", time.Unix(1, 0), "1970-01-01T00:00:01Z"},
		{"one millisecond", time.Unix(0, 1_000_000), "1970-01-01T00:00:00.001Z"},
		{"3 digits", time.Unix(0, 846_000_000), "1970-01-01T00:00:00.846Z"},
		{"3 digits with trailing zeros kept", time.Unix(0, 800_000_000), "1970-01-01T00:00:00.800Z"},
		{"6 digits", time.Unix(0, 123_456_000), "1970-01-01T00:00:00.123456Z"},
		{"one microsecond", time.Unix(0, 1_000), "1970-01-01T00:00:00.000001Z"},
		{"9 digits", time.Unix(0, 123_456_789), "1970-01-01T00:00:00.123456789Z"},
		{"one nanosecond", time.Unix(0, 1), "1970-01-01T00:00:00.000000001Z"},
		{"a 2026 instant", time.Date(2026, time.January, 5, 8, 26, 7, 846_000_000, time.UTC), "2026-01-05T08:26:07.846Z"},
		{"a minute-aligned instant", time.Date(2026, time.October, 27, 21, 49, 0, 0, time.UTC), "2026-10-27T21:49:00Z"},
		{"a local time is converted to UTC", time.Date(2026, time.October, 27, 22, 49, 39, 0, zone), "2026-10-27T21:49:39Z"},
		{"the date moves with the offset", time.Date(2026, time.January, 1, 0, 30, 0, 0, zone), "2025-12-31T23:30:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := civil.FormatInstant(c.t); got != c.want {
				t.Errorf("FormatInstant = %s, want %s", got, c.want)
			}
		})
	}
}

func TestGo_parseInstantReadsAnOffsetDateTime(t *testing.T) {
	cases := []struct {
		text string
		want string // Instant.parse(text).toString()
	}{
		{"2026-01-05T08:26:07.846Z", "2026-01-05T08:26:07.846Z"},
		{"2026-01-05T08:26:07Z", "2026-01-05T08:26:07Z"},
		{"2026-01-05T08:26:07.5Z", "2026-01-05T08:26:07.500Z"},
		{"2026-01-05T08:26:07.123456Z", "2026-01-05T08:26:07.123456Z"},
		{"2026-01-05T08:26:07.123456789Z", "2026-01-05T08:26:07.123456789Z"},
		{"2026-01-05T09:26:07+01:00", "2026-01-05T08:26:07Z"},
		{"2026-01-05T08:26:07-05:30", "2026-01-05T13:56:07Z"},
		{"2026-01-05T00:30:00+01:00", "2026-01-04T23:30:00Z"},
		{"1970-01-01T00:00:00Z", "1970-01-01T00:00:00Z"},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			got, err := civil.ParseInstant(c.text)
			if err != nil {
				t.Fatal(err)
			}
			if s := civil.FormatInstant(got); s != c.want {
				t.Errorf("FormatInstant(ParseInstant(%q)) = %s, want %s", c.text, s, c.want)
			}
		})
	}
	// Instant.parse("1970-01-01T00:00:00.840Z") is Instant.ofEpochSecond(0, 840_000_000).
	got, err := civil.ParseInstant("1970-01-01T00:00:00.840Z")
	if err != nil || !got.Equal(time.Unix(0, 840_000_000)) {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestGo_parseInstantRefusesWhatInstantParseRefuses(t *testing.T) {
	bad := []string{
		"", "garbage", "2026-01-05", "2026-01-05T08:26:07", "2026-01-05 08:26:07Z", "2026-01-05T08:26:07 Z",
		"2026-02-30T08:26:07Z", "2026-01-05T25:26:07Z", "2026-01-05T08:60:07Z", "2026-01-05T08:26:07.Z",
		"2026-01-05T08:26:07+0100x", "1767601567", " 2026-01-05T08:26:07Z", "2026-01-05T08:26:07Z ",
	}
	for _, text := range bad {
		t.Run(text, func(t *testing.T) {
			got, err := civil.ParseInstant(text)
			if err == nil {
				t.Fatalf("ParseInstant(%q) = %v, want a refusal", text, got)
			}
			if !errors.Is(err, civil.ErrSyntax) {
				t.Errorf("error %v does not wrap ErrSyntax", err)
			}
			if !got.IsZero() {
				t.Errorf("a refused parse returned %v", got)
			}
		})
	}
}

// The gateway's requestTimestamp is a date-time without a zone; FormatInstant and Format never mix.
func TestGo_stringFormatAndISOAreThreeForms(t *testing.T) {
	d := civil.MustParseDateTime("2026-10-27T23:49")
	if d.String() == d.Format() || d.Format() != d.ISO() {
		t.Errorf("String %q, Format %q, ISO %q", d.String(), d.Format(), d.ISO())
	}
	fractional := civil.MustParseDateTime("2026-10-27T23:49:07.5")
	if fractional.String() == fractional.ISO() || fractional.Format() == fractional.ISO() {
		t.Errorf("String %q, Format %q, ISO %q", fractional.String(), fractional.Format(), fractional.ISO())
	}
}
