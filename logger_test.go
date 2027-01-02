package log

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdLog "log"
	"log/slog"
	"math"
	"math/rand"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

// TestAppendFloat checks that appendFloat writes the same bytes as
// encoding/json, which is the contract it was copied from. The integral fast
// path relies on this test to stay byte for byte compatible.
func TestAppendFloat(t *testing.T) {
	values := []float64{
		0, math.Copysign(0, -1), 1, -1, 1.5, -1.5, 123.2, 1500, -1500, 1e6, 1e-6,
		1e-7, 1e15, 1e18, 1 << 53, -(1 << 53), 1<<53 + 2, 1e21, 1e22,
		math.MaxFloat64, math.SmallestNonzeroFloat64, 5e-324, 0.1, 1.0 / 3.0,
		123456789.123456789,
	}

	// Random bit patterns cover denormals, huge and tiny exponents. NaN and
	// infinities are skipped because encoding/json rejects them while
	// appendFloat writes them as strings.
	random := rand.New(rand.NewSource(20260913))
	for range 10000 {
		if f := math.Float64frombits(random.Uint64()); !math.IsNaN(f) && !math.IsInf(f, 0) {
			values = append(values, f)
		}
	}

	for _, f := range values {
		want, err := json.Marshal(f)
		if err != nil {
			t.Fatalf("json.Marshal(%v): %v", f, err)
		}
		if got := appendFloat(nil, f, 64); string(got) != string(want) {
			t.Fatalf("appendFloat(%v, 64) = %s, want %s", f, got, want)
		}

		f32 := float32(f)
		if math.IsNaN(float64(f32)) || math.IsInf(float64(f32), 0) {
			continue
		}
		want32, err := json.Marshal(f32)
		if err != nil {
			t.Fatalf("json.Marshal(float32(%v)): %v", f, err)
		}
		// Entry.Float32 and Any(float32) both hand an exact float32 value to
		// appendFloat, so the test does the same.
		if got := appendFloat(nil, float64(f32), 32); string(got) != string(want32) {
			t.Fatalf("appendFloat(%v, 32) = %s, want %s", f, got, want32)
		}
	}

	for _, c := range []struct {
		f    float64
		want string
	}{
		{math.NaN(), `"NaN"`},
		{math.Inf(1), `"+Inf"`},
		{math.Inf(-1), `"-Inf"`},
	} {
		if got := appendFloat(nil, c.f, 64); string(got) != c.want {
			t.Fatalf("appendFloat(%v, 64) = %s, want %s", c.f, got, c.want)
		}
	}
}

func BenchmarkAppendFloat(b *testing.B) {
	for _, c := range []struct {
		name string
		f    float64
	}{
		{"integral", 1500},
		{"fraction", 123.2},
	} {
		b.Run(c.name, func(b *testing.B) {
			buf := make([]byte, 0, 64)
			for i := 0; i < b.N; i++ {
				buf = appendFloat(buf[:0], c.f, 64)
			}
			_ = buf
		})
	}
}

func TestLoggerDefault(t *testing.T) {
	notTest = false

	DefaultLogger.Caller = 1
	Trace().Str("foo", "bar").Msg("hello from Trace")
	Debug().Str("foo", "bar").Msg("hello from Debug")
	Info().Str("foo", "bar").Msg("hello from Info")

	DefaultLogger.Caller = -1
	Warn().Str("foo", "bar").Msg("hello from Warn")
	Error().Str("foo", "bar").Msg("hello from Error")
	Fatal().Str("foo", "bar").Msg("hello from Fatal")
	Panic().Str("foo", "bar").Msg("hello from Panic")

	DefaultLogger.Caller = 0
	Printf("hello from %s", "Printf")
}

func TestLoggerInfo(t *testing.T) {
	ipv4Addr, ipv4Net, err := net.ParseCIDR("192.0.2.1/24")
	if err != nil {
		t.Fatalf("net.ParseCIDR error: %+v", err)
	}

	logger := Logger{
		Level: ParseLevel("debug"),
	}
	logger.Info().
		Caller(-1).
		Bool("bool", true).
		Bools("bools", []bool{false}).
		Bools("bools", []bool{true, false}).
		Dur("1_sec", time.Second+2*time.Millisecond+30*time.Microsecond+400*time.Nanosecond).
		Dur("1_sec", -time.Second+2*time.Millisecond+30*time.Microsecond+400*time.Nanosecond).
		Durs("hour_minute_second", []time.Duration{time.Hour, time.Minute, time.Second, -time.Second}).
		Err(errors.New("test error")).
		Err(nil).
		AnErr("an_error", fmt.Errorf("an %w", errors.New("test error"))).
		AnErr("an_error", nil).
		Int64("goid", Goid()).
		Float32("float32", 1.111).
		Floats32("float32", []float32{1.111}).
		Floats32("float32", []float32{1.111, 2.222}).
		Float64("float64", 1.111).
		Floats64("float64", []float64{1.111, 2.222}).
		Uint64("uint64", 1234567890).
		Uint32("uint32", 123).
		Uint16("uint16", 123).
		Uint8("uint8", 123).
		Int64("int64", 1234567890).
		Int32("int32", 123).
		Int16("int16", 123).
		Int8("int8", 123).
		Int("int", 123).
		Uints64("uints64", []uint64{1234567890, 1234567890}).
		Uints32("uints32", []uint32{123, 123}).
		Uints16("uints16", []uint16{123, 123}).
		Uints8("uints8", []uint8{123, 123}).
		Uints("uints", []uint{123, 123}).
		Ints64("ints64", []int64{1234567890, 1234567890}).
		Ints32("ints32", []int32{123, 123}).
		Ints16("ints16", []int16{123, 123}).
		Ints8("ints8", []int8{123, 123}).
		Ints("ints", []int{123, 123}).
		Func(func(e *Entry) { e.Str("func", "func_output") }).
		RawJSON("raw_json", []byte("{\"a\":1,\"b\":2}")).
		RawJSONStr("raw_json", "{\"c\":1,\"d\":2}").
		Hex("hex", []byte("\"<>?'")).
		Bytes("bytes1", []byte("bytes1")).
		Bytes("bytes2", []byte("\"<>?'")).
		BytesOrNil("bytes3", []byte("\"<>?'")).
		Bytes("nil_bytes_1", nil).
		BytesOrNil("nil_bytes_2", nil).
		Str("foobar", "\"\\\t\r\n\f\b\x00<>?'").
		Strs("strings", []string{"a", "b", "\"<>?'"}).
		Stringer("stringer", nil).
		Stringer("stringer", ipv4Addr).
		GoStringer("gostringer", nil).
		GoStringer("gostringer", binary.BigEndian).
		Time("now_1", timeNow().In(time.FixedZone("UTC-7", -7*60*60))).
		Times("now_2", []time.Time{timeNow(), timeNow()}).
		TimeFormat("now_3", time.RFC3339, timeNow()).
		TimeFormat("now_3_1", TimeFormatUnix, timeNow()).
		TimeFormat("now_3_2", TimeFormatUnixMs, timeNow()).
		TimeFormat("now_3_3", TimeFormatUnixWithMs, timeNow()).
		TimesFormat("now_4", time.RFC3339, []time.Time{timeNow(), timeNow()}).
		TimeDiff("time_diff_1", timeNow().Add(time.Second), timeNow()).
		TimeDiff("time_diff_2", time.Time{}, timeNow()).
		Type("ip_type", ipv4Addr).
		Stringer("ip_str", ipv4Addr).
		GoStringer("big_edian", binary.BigEndian).
		IPAddr("ip6", net.ParseIP("2001:4860:4860::8888")).
		IPAddr("ip4", ipv4Addr).
		IPPrefix("ip_prefix", *ipv4Net).
		NetAddr("net_addr", net.TCPAddrFromAddrPort(netip.MustParseAddrPort("1.1.1.1:53"))).
		NetIPAddrs("netip_addr", []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("2001:4860:4860::8888")}).
		MACAddr("mac", net.HardwareAddr{0x00, 0x00, 0x5e, 0x00, 0x53, 0x01}).
		Xid("xid", NewXID()).
		Errs("errors", []error{errors.New("error1"), nil, errors.New("error3")}).
		Interface("console_writer", ConsoleWriter{ColorOutput: true}).
		Interface("time.Time", timeNow()).
		KeysAndValues("foo", "bar", "number", 42).
		Msgf("this is a \"%s\"", "test")
}

func TestLoggerNil(t *testing.T) {
	e := Info()
	e.Caller(1).Str("foo", "bar").Int("num", 42).Msgf("this is a nil entry test")

	ipv4Addr, ipv4Net, err := net.ParseCIDR("192.0.2.1/24")
	if err != nil {
		t.Fatalf("net.ParseCIDR error: %+v", err)
	}

	logger := Logger{
		Level: ParseLevel("info"),
	}
	logger.Debug().
		Caller(1).
		Bool("bool", true).
		Bools("bools", []bool{true, false}).
		Dur("1_hour", time.Hour).
		Durs("hour_minute_second", []time.Duration{time.Hour, time.Minute, time.Second}).
		Err(errors.New("test error")).
		Err(nil).
		AnErr("an_error", fmt.Errorf("an %w", errors.New("test error"))).
		AnErr("an_error", nil).
		Float32("float32", 1.111).
		Floats32("float32", []float32{1.111}).
		Float64("float64", 1.111).
		Floats64("float64", []float64{1.111}).
		Floats64("float64", []float64{1.111}).
		Uint64("uint64", 1234567890).
		Uint32("uint32", 123).
		Uint16("uint16", 123).
		Uint8("uint8", 123).
		Int64("int64", 1234567890).
		Int32("int32", 123).
		Int16("int16", 123).
		Int8("int8", 123).
		Int("int", 123).
		Uints64("uints64", []uint64{1234567890, 1234567890}).
		Uints32("uints32", []uint32{123, 123}).
		Uints16("uints16", []uint16{123, 123}).
		Uints8("uints8", []uint8{123, 123}).
		Uints("uints", []uint{123, 123}).
		Ints64("ints64", []int64{1234567890, 1234567890}).
		Ints32("ints32", []int32{123, 123}).
		Ints16("ints16", []int16{123, 123}).
		Ints8("ints8", []int8{123, 123}).
		Ints("ints", []int{123, 123}).
		Func(func(e *Entry) { e.Str("func", "func_output") }).
		RawJSON("raw_json", []byte("{\"a\":1,\"b\":2}")).
		RawJSONStr("raw_json", "{\"c\":1,\"d\":2}").
		Hex("hex", []byte("\"<>?'")).
		Bytes("bytes1", []byte("bytes1")).
		Bytes("bytes2", []byte("\"<>?'")).
		BytesOrNil("bytes3", []byte("\"<>?'")).
		BytesOrNil("bytes4", nil).
		Byte("zero", 0).
		Str("foobar", "\"\\\t\r\n\f\b\x00<>?'").
		Strs("strings", []string{"a", "b", "\"<>?'"}).
		Stringer("stringer", nil).
		Stringer("stringer", ipv4Addr).
		GoStringer("gostringer", nil).
		GoStringer("gostringer", binary.BigEndian).
		Time("now_1", timeNow()).
		Times("now_2", []time.Time{timeNow(), timeNow()}).
		TimeFormat("now_3", time.RFC3339, timeNow()).
		TimesFormat("now_4", time.RFC3339, []time.Time{timeNow(), timeNow()}).
		TimeDiff("time_diff_1", timeNow().Add(time.Second), timeNow()).
		TimeDiff("time_diff_2", time.Time{}, timeNow()).
		IPAddr("ip6", net.ParseIP("2001:4860:4860::8888")).
		Type("ip_type", ipv4Addr).
		IPAddr("ip4", ipv4Addr).
		IPPrefix("ip_prefix", *ipv4Net).
		MACAddr("mac", net.HardwareAddr{0x00, 0x00, 0x5e, 0x00, 0x53, 0x01}).
		Xid("xid", NewXID()).
		Errs("errors", []error{errors.New("error1"), nil, errors.New("error3")}).
		Interface("console_writer", ConsoleWriter{ColorOutput: true}).
		Interface("time.Time", timeNow()).
		KeysAndValues("foo", "bar", "number", 42).
		Msgf("this is a \"%s\"", "test")
}

func TestLoggerInterface(t *testing.T) {
	logger := Logger{
		Level: ParseLevel("debug"),
	}

	var normalStruct = struct {
		Rate string
		Low  int
		High float32
	}{"15", 16, 123.2}

	var cyclicStruct struct {
		Value any
	}

	cyclicStruct.Value = &cyclicStruct

	logger.Info().
		Caller(-1).
		Interface("a", 1).
		Interface("b", 1.2).
		Interface("c", "str").
		Interface("a_normal_struct", normalStruct).
		Interface("a_cyclic_struct", cyclicStruct).
		Msgf("this is a cyclic struct test")
}

type testMarshalObject struct {
	I int
	N string
}

func (o *testMarshalObject) MarshalObject(e *Entry) {
	e.Int("id", o.I).Str("name", o.N)
}

type nullMarshalObject struct {
	I int
	N string
}

func (o *nullMarshalObject) MarshalObject(e *Entry) {
	e.Int("i", o.I).Str("n", o.N)
}

func TestLoggerObject(t *testing.T) {
	logger := Logger{
		Level: ParseLevel("debug"),
	}

	logger.Info().Object("test_object", &testMarshalObject{1, "foo"}).Msg("this is a object test")
	logger.Info().EmbedObject(&testMarshalObject{1, "foo"}).Msg("this is a object test")
	logger.Info().Object("empty_object", nil).Msg("this is a empty_object test")
	logger.Info().EmbedObject(nil).Msg("this is a empty_object test")

	logger.Info().Object("null_object", &nullMarshalObject{3, "xxx"}).Msg("this is a empty_object test")
	logger.Info().EmbedObject(&nullMarshalObject{3, "xxx"}).Msg("this is a empty_object test")

	var nilObjct *nullMarshalObject
	var nilIface ObjectMarshaler = nilObjct
	logger.Info().Object("null_object_2", nilIface).Msg("this is a null_object_2 test")
	logger.Info().EmbedObject(nilIface).Msg("this is a null_object_2 test")
}

func TestLoggerObjects(t *testing.T) {
	logger := Logger{
		Level: ParseLevel("debug"),
	}

	logger.Info().Objects("bad_objects", "1234").Msg("this is a anys test")

	objects1 := []*testMarshalObject{
		{1, "foo"},
		{2, "bar"},
		nil,
	}
	logger.Info().Objects("objects1", objects1).Msg("this is a objects1 test")

	var nullObject ObjectMarshaler
	objects2 := []any{
		nullObject,
		&testMarshalObject{3, "ok"},
		nil,
		"1234",
		&testMarshalObject{4, "haha"},
	}
	logger.Info().Objects("objects2", objects2).Msg("this is a objects2 test")

	type TestObjects []*testMarshalObject
	objects3 := TestObjects{
		nil,
		&testMarshalObject{3, "ok"},
		nil,
		&testMarshalObject{4, "haha"},
		nil,
	}
	logger.Info().Objects("objects3", objects3).Msg("this is a objects2 test")
}

func TestLoggerLog(t *testing.T) {
	logger := Logger{
		Level: ParseLevel("debug"),
	}

	logger.Log().Msgf("this is a no level log")

	logger.Caller = 1
	logger.Log().Msgf("this is a no level log with caller")
}

func TestLoggerByte(t *testing.T) {
	logger := Logger{
		Level: ParseLevel("debug"),
	}

	logger.Info().Byte("gender", 'm').Msg("")
	logger.Info().Byte("quote", '"').Msg("")
	logger.Info().Byte("reverse", '\\').Msg("")
	logger.Info().Byte("cf", '\n').Msg("")
	logger.Info().Byte("cr", '\r').Msg("")
	logger.Info().Byte("tab", '\t').Msg("")
	logger.Info().Byte("forward", '\f').Msg("")
	logger.Info().Byte("back", '\b').Msg("")
	logger.Info().Byte("less", '<').Msg("")
	logger.Info().Byte("singlequote", '\'').Msg("")
	logger.Info().Byte("zerobyte", '\x00').Msg("")
}

func TestLoggerSetLevel(t *testing.T) {
	DefaultLogger.SetLevel(InfoLevel)
	Warn().Msg("1. i am a warn log")
	Info().Msg("2. i am a info log")
	Debug().Msg("3. i am a debug log")
	Trace().Msg("3. i am a trace log")
	DefaultLogger.SetLevel(TraceLevel)
	Info().Msg("4. i am a info log")
	Debug().Msg("5. i am a debug log")
	Trace().Msg("5. i am a trace log")
}

func TestLoggerStack(t *testing.T) {
	Info().Stack().Msg("this is single stack log entry")
}

func TestLoggerEnabled(t *testing.T) {
	DefaultLogger.SetLevel(InfoLevel)
	Debug().Stack().Msgf("hello %s", "world")
	if Debug().Enabled() {
		t.Fatal("debug level should enabled")
	}
}

func TestLoggerDiscard(t *testing.T) {
	Info().Stack().Str("foo", "bar").Discard()
	DefaultLogger.SetLevel(InfoLevel)
	Debug().Stack().Str("foo", "bar").Discard()
}

func TestLoggerWithLevel(t *testing.T) {
	DefaultLogger.WithLevel(InfoLevel).Msg("this is with level log entry")
	DefaultLogger.Caller = 1
	DefaultLogger.WithLevel(InfoLevel).Msg("this is with level caller log entry")
}

func TestLoggerCaller(t *testing.T) {
	notTest = false

	DefaultLogger.Caller = 1
	DefaultLogger.SetLevel(TraceLevel)
	Trace().Str("foo", "bar").Msg("hello from Trace")
	Debug().Str("foo", "bar").Msg("hello from Debug")
	Info().Str("foo", "bar").Msg("hello from Info")
	Warn().Str("foo", "bar").Msg("hello from Warn")
	Error().Str("foo", "bar").Msg("hello from Error")
	Fatal().Str("foo", "bar").Msg("hello from Fatal")
	Panic().Str("foo", "bar").Msg("hello from Panic")
	Printf("hello from %s", "Printf")

	logger := Logger{
		Level:  ParseLevel("trace"),
		Caller: 1,
	}
	logger.Trace().Str("foo", "bar").Msg("hello from Trace")
	logger.Debug().Str("foo", "bar").Msg("hello from Debug")
	logger.Info().Str("foo", "bar").Msg("hello from Info")
	logger.Warn().Str("foo", "bar").Msg("hello from Warn")
	logger.Error().Str("foo", "bar").Msg("hello from Error")
	logger.Fatal().Str("foo", "bar").Msg("hello from Fatal")
	logger.Panic().Str("foo", "bar").Msg("hello from Panic")
	logger.Printf("hello from %s", "Printf")
}

func logGenericCaller[T any](logger *Logger, value T) {
	logger.Info().Any("value", value).Msg("generic caller")
}

func TestLoggerGenericCaller(t *testing.T) {
	for _, test := range []struct {
		name   string
		caller int
		want   string
	}{
		{"short", 1, "log.logGenericCaller[...]"},
		{"full", -1, "github.com/phuslu/log.logGenericCaller[...]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := Logger{Level: InfoLevel, Caller: test.caller, Writer: &IOWriter{Writer: &buf}}
			logGenericCaller(&logger, struct {
				Count int `json:"count"`
			}{Count: 42})

			var fields map[string]any
			if err := json.Unmarshal(buf.Bytes(), &fields); err != nil {
				t.Fatalf("invalid JSON: %v; log: %s", err, &buf)
			}
			if got := fields[CallerFuncKey]; got != test.want {
				t.Errorf("callerfunc = %q, want %q", got, test.want)
			}
		})
	}
}

func TestLoggerTimeField(t *testing.T) {
	logger := Logger{}

	logger.TimeField = "_time"
	logger.Printf("this is no level and _time field log")
}

func TestEntryUnixMilliseconds(t *testing.T) {
	for _, tc := range []struct {
		at          time.Time
		ms, seconds string
	}{
		{time.UnixMilli(1700000000007), "1700000000007", "1700000000.007"},
		{time.UnixMilli(42), "42", "0.042"},
		{time.UnixMilli(1234), "1234", "1.234"},
		{time.Unix(0, -1), "-1", "-0.001"},
		{time.UnixMilli(-1200), "-1200", "-1.200"},
		{time.Time{}, "-62135596800000", "-62135596800.000"},
	} {
		var buf bytes.Buffer
		logger := Logger{Writer: IOWriter{&buf}}
		times := []time.Time{tc.at, time.Unix(0, 0)}
		logger.Info().
			TimeFormat("ms", TimeFormatUnixMs, tc.at).
			TimeFormat("seconds", TimeFormatUnixWithMs, tc.at).
			TimesFormat("msList", TimeFormatUnixMs, times).
			TimesFormat("secondsList", TimeFormatUnixWithMs, times).
			Msg("sample")

		var fields map[string]json.RawMessage
		if err := json.Unmarshal(buf.Bytes(), &fields); err != nil {
			t.Errorf("%v: invalid JSON: %v", tc.at, err)
			continue
		}
		for key, want := range map[string]string{
			"ms":          tc.ms,
			"seconds":     tc.seconds,
			"msList":      "[" + tc.ms + ",0]",
			"secondsList": "[" + tc.seconds + ",0.000]",
		} {
			if got := string(fields[key]); got != want {
				t.Errorf("%v: %s = %s, want %s", tc.at, key, got, want)
			}
		}
	}
}

func TestLoggerTimeFormat(t *testing.T) {
	logger := Logger{}

	logger.TimeFormat = TimeFormatUnix
	logger.Info().Int64("timestamp_ms", timeNow().UnixNano()/1000000).Msg("this is unix time log entry")

	logger.TimeFormat = TimeFormatUnixMs
	logger.Info().Int64("timestamp_ms", timeNow().UnixNano()/1000000).Msg("this is unix_ms time log entry")

	logger.TimeFormat = TimeFormatUnixWithMs
	logger.Info().Int64("timestamp_ms", timeNow().UnixNano()/1000000).Msg("this is unix_with_ms time log entry")

	logger.TimeFormat = time.RFC3339Nano
	logger.Info().Int64("timestamp_ms", timeNow().UnixNano()/1000000).Msg("this is rfc3339 time log entry")
}

func TestLoggerTimeLocation(t *testing.T) {
	logger := Logger{}

	for _, format := range []string{"", time.RFC822} {
		logger.TimeFormat = format

		logger.TimeLocation = nil
		logger.Info().Msgf("this is TimeFormat=%#v TimeLocation=nil log entry", logger.TimeFormat)

		logger.TimeLocation = time.Local
		logger.Info().Msgf("this is TimeFormat=%#v TimeLocation=time.Local log entry", logger.TimeFormat)

		logger.TimeLocation = time.UTC
		logger.Info().Msgf("this is TimeFormat=%#v TimeLocation=time.UTC log entry", logger.TimeFormat)

		logger.TimeLocation, _ = time.LoadLocation("Asia/Singapore")
		logger.Info().Msgf("this is TimeFormat=%#v TimeLocation=Asia/Singapore log entry", logger.TimeFormat)

		logger.TimeLocation, _ = time.LoadLocation("America/New_York")
		logger.Info().Msgf("this is TimeFormat=%#v TimeLocation=America/New_York log entry", logger.TimeFormat)
	}
}

func TestLoggerTimeOffset(t *testing.T) {
	logger := Logger{}

	timeOffset = -7 * 3600
	timeZone = "-07:00"

	logger.Info().Msg("this is -7:00 timezone time log entry")
}

// TestAbsDateTime checks the in-package calendar math against the time package
// for every month boundary of a leap year, a common year, the century leap
// rules, and a spread of sampled and random seconds across the supported range.
func TestAbsDateTime(t *testing.T) {
	check := func(sec int64) {
		t.Helper()
		year, month, day, hour, min, s := absDateTime(uint64(sec + 9223372028715321600))
		tm := time.Unix(sec, 0).UTC()
		if year != tm.Year() || month != tm.Month() || day != tm.Day() || hour != tm.Hour() || min != tm.Minute() || s != tm.Second() {
			t.Fatalf("absDateTime(%d) = %04d-%02d-%02dT%02d:%02d:%02d, time.Unix says %s",
				sec, year, month, day, hour, min, s, tm.Format("2006-01-02T15:04:05"))
		}
	}

	const (
		year1     = -62135596800 // 0001-01-01T00:00:00Z
		year9999  = 253402300799 // 9999-12-31T23:59:59Z
		yearRange = 253402300800 - year1
	)

	// month boundaries of a leap year, a non-leap year and the century rules
	for _, year := range []int{1900, 2000, 2024, 2025, 2100} {
		for month := time.January; month <= time.December; month++ {
			for _, day := range []int{1, 28, 29} {
				tm := time.Date(year, month, day, 23, 59, 59, 0, time.UTC)
				if tm.Month() != month || tm.Day() != day {
					continue // 29 February of a common year
				}
				check(tm.Unix())
			}
		}
	}

	for sec := int64(year1); sec <= year9999; sec += 86400*97 + 13 {
		check(sec)
	}

	r := rand.New(rand.NewSource(0))
	for range 200000 {
		check(r.Int63n(yearRange) + year1)
	}
}

func TestLoggerContext(t *testing.T) {
	ctx := NewContext(nil).Bool("ctx_bool", true).Str("ctx_str", "ctx str").Value()

	logger := Logger{Level: InfoLevel}
	logger.Trace().Context(ctx).Int("no0", 0).Msg("this is zero context log entry")
	logger.Debug().Context(ctx).Int("no0", 0).Msg("this is zero context log entry")
	logger.Info().Context(ctx).Int("no1", 1).Msg("this is first context log entry")
	logger.Info().Context(ctx).Int("no2", 2).Msg("this is second context log entry")
}

func TestLoggerContext2(t *testing.T) {
	notTest = false

	DefaultLogger.Context = NewContext(nil).Str("ctx", "some_ctx").Int("n", 42).Value()

	Trace().Str("foo", "bar").Msg("hello from Trace")
	Debug().Str("foo", "bar").Msg("hello from Debug")
	Info().Str("foo", "bar").Msg("hello from Info")
	Warn().Str("foo", "bar").Msg("hello from Warn")
	Error().Str("foo", "bar").Msg("hello from Error")
	Fatal().Str("foo", "bar").Msg("hello from Fatal")
	Panic().Str("foo", "bar").Msg("hello from Panic")
	Printf("hello from %s", "Printf")
}

func TestLoggerContextDict(t *testing.T) {
	ctx := NewContext(nil).Bool("ctx_bool", true).Str("ctx_str", "ctx str").Value()

	logger := Logger{Level: InfoLevel, Writer: &ConsoleWriter{ColorOutput: true}}
	logger.Trace().Dict("akey", ctx).Int("no0", 0).Msg("this is zero dict log entry")
	logger.Debug().Dict("akey", ctx).Int("no0", 0).Msg("this is zero dict log entry")
	logger.Info().Dict("akey", ctx).Int("no1", 1).Msg("this is first dict log entry")
	logger.Info().
		Dict("a", NewContext(nil).
			Bool("b", true).
			Dict("c", NewContext(nil).
				Bool("d", true).
				Str("e", "a str").
				Value()).
			Value()).
		Msg("")

	ctx = NewContext(nil).Value()
	logger.Trace().Dict("akey", ctx).Int("no0", 0).Msg("this is zero dict log entry")
	logger.Debug().Dict("akey", ctx).Int("no0", 0).Msg("this is zero dict log entry")
	logger.Info().Dict("akey", ctx).Int("no1", 1).Msg("this is first dict log entry")
}

func TestLoggerFields(t *testing.T) {
	ipv4Addr, ipv4Net, err := net.ParseCIDR("192.0.2.1/24")
	if err != nil {
		t.Fatalf("net.ParseCIDR error: %+v", err)
	}

	logger := Logger{
		Level:  InfoLevel,
		Caller: 1,
		Writer: &ConsoleWriter{ColorOutput: true, EndWithMessage: true},
	}

	logger.Info().Fields(Fields{
		"bool":               true,
		"bools":              []bool{false},
		"bools_2":            []bool{true, false},
		"1_hour":             time.Hour,
		"hour_minute_second": []time.Duration{time.Hour, time.Minute, time.Second},
		"error":              errors.New("test error"),
		"an_error":           fmt.Errorf("an %w", errors.New("test error")),
		"an_nil_error":       nil,
		"dict":               NewContext(nil).Str("foo", "bar").Int("no", 1).Value(),
		"float32":            float32(1.111),
		"float32_2":          []float32{1.111},
		"float32_3":          []float32{1.111, 2.222},
		"float64":            float64(1.111),
		"float64_2":          []float64{1.111, 2.222},
		"int64":              int64(1234567890),
		"int32":              int32(123),
		"int16":              int16(123),
		"int8":               int8(123),
		"int":                int(123),
		"uint64":             uint64(1234567890),
		"uint32":             uint32(123),
		"uint16":             uint16(123),
		"uint8":              uint8(123),
		"uint":               uint(123),
		"raw_json":           []byte("{\"a\":1,\"b\":2}"),
		"hex":                []byte("\"<>?'"),
		"bytes1":             []byte("bytes1"),
		"bytes2":             []byte("\"<>?'"),
		"foobar":             "\"\\\t\r\n\f\b\x00<>?'",
		"strings":            []string{"a", "b", "\"<>?'"},
		"stringer_1":         nil,
		"stringer_2":         ipv4Addr,
		"gostringer_1":       nil,
		"gostringer_2":       binary.BigEndian,
		"now_1":              timeNow(),
		"ip_str":             ipv4Addr,
		"big_edian":          binary.BigEndian,
		"ip6":                net.ParseIP("2001:4860:4860::8888"),
		"ip4":                ipv4Addr,
		"ip_prefix":          *ipv4Net,
		"mac":                net.HardwareAddr{0x00, 0x00, 0x5e, 0x00, 0x53, 0x01},
		"errors":             []error{errors.New("error1"), nil, errors.New("error3")},
		"console_writer":     ConsoleWriter{ColorOutput: true},
		"time.Time":          timeNow(),
		"buffer":             bytes.NewBuffer([]byte("a_bytes_buffer")),
	}).Msg("this is a fields test")
}

func TestWriterFunc(t *testing.T) {
	logger := Logger{
		Writer: WriterFunc(func(e *Entry) (int, error) {
			if e.Level >= ErrorLevel {
				return os.Stderr.Write(e.Value())
			} else {
				return os.Stdout.Write(e.Value())
			}
		}),
	}

	logger.Info().Msg("a stdout entry")
	logger.Error().Msg("a stderr entry")
}

type errno uint

func (e errno) Error() string {
	return fmt.Sprintf("errno: %d", e)
}

func (e errno) Format(s fmt.State, verb rune) {
	switch verb {
	case 'v':
		if e == 0 {
			fmt.Fprintf(s, "%d", e)
			return
		}
		fmt.Fprintf(s, "stack layer: %v\t", e-1)
	case 's':
		fmt.Fprintf(s, "errno: %d", e)
	}
}

func TestLoggerErrorStack(t *testing.T) {
	logger := Logger{Level: TraceLevel, Writer: &ConsoleWriter{ColorOutput: true}}
	logger.Info().Err(errno(0)).Msg("log errno(0) here")
	logger.Info().Err(errno(1)).Msg("log errno(1) here")
	logger.Info().Err(errno(2)).Msg("log errno(2) here")
	logger.Info().Err(errno(3)).Msg("log errno(3) here")
}

func TestFixMissingErrEntry(t *testing.T) {
	var b bytes.Buffer
	logger := Logger{Level: TraceLevel, Writer: &IOWriter{Writer: &b}}
	logger.Err(errors.New("test error")).Msg("log error here")
	if !strings.Contains(b.String(), `"error":"test error"`) {
		t.Fatal("logger.Err need an error entry if err != nil")
	}
	b.Reset()
	logger.Err(nil).Msg("log info here")
	if !strings.Contains(b.String(), `"level":"info"`) {
		t.Fatal("logger.Err need info level if err == nil")
	}
}

// marshalObjectError implements both error and ObjectMarshaler.
type marshalObjectError struct {
	Code int
	Msg  string
}

func (e *marshalObjectError) Error() string { return e.Msg }

func (e *marshalObjectError) MarshalObject(entry *Entry) {
	entry.Int("code", e.Code).Str("message", e.Msg)
}

func TestAnErrObjectMarshaler(t *testing.T) {
	var b bytes.Buffer
	logger := Logger{Level: TraceLevel, Writer: &IOWriter{Writer: &b}}
	logger.Info().Err(&marshalObjectError{Code: 500, Msg: "boom"}).Msg("log object error here")

	out := b.Bytes()
	if !json.Valid(out) {
		t.Fatalf("Err(ObjectMarshaler) must emit valid JSON, got: %s", out)
	}
	if !strings.Contains(b.String(), `"error":{"code":500,"message":"boom"}`) {
		t.Fatalf("Err(ObjectMarshaler) must nest the object under error, got: %s", out)
	}
	if strings.Contains(b.String(), `"error":,`) {
		t.Fatalf("Err(ObjectMarshaler) leaked a leading comma, got: %s", out)
	}
}

type anyObjectMarshaler struct{ Code int }

func (o *anyObjectMarshaler) MarshalObject(e *Entry) {
	e.Int("code", o.Code)
	e.Str("message", "boom")
}

type anyEmptyMarshaler struct{}

func (o *anyEmptyMarshaler) MarshalObject(e *Entry) {}

func TestAnyObjectMarshaler(t *testing.T) {
	var buf bytes.Buffer
	logger := Logger{Writer: &IOWriter{&buf}}
	logger.Info().Any("payload", &anyObjectMarshaler{500}).Msg("")
	got := string(bytes.TrimSpace(buf.Bytes()))
	if !strings.Contains(got, `"payload":{"code":500,"message":"boom"}`) {
		t.Fatalf("Any did not wrap the object: %s", got)
	}
	if !json.Valid([]byte(got)) {
		t.Fatalf("Any emitted invalid json: %s", got)
	}

	buf.Reset()
	logger.Info().Any("payload", &anyEmptyMarshaler{}).Msg("")
	got = string(bytes.TrimSpace(buf.Bytes()))
	if !strings.Contains(got, `"payload":null`) {
		t.Fatalf("Any on an empty marshaler should match Object and write null: %s", got)
	}
}

func BenchmarkLogger(b *testing.B) {
	logger := Logger{
		TimeFormat: TimeFormatUnix,
		Level:      DebugLevel,
		Writer:     IOWriter{io.Discard},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		logger.Info().Str("foo", "bar").Msgf("hello %s", "world")
	}
}

// TestLoggerTimeFormatHeader checks that the built-in header time fast path
// emits exactly what time.AppendFormat would for the same instant, for the
// empty default, time.RFC3339 and time.RFC3339Nano, across nil/time.UTC/
// time.Local (fast path) and a custom location (AppendFormat fallback). The
// empty default renders fixed millisecond digits, time.RFC3339Nano drops
// trailing zeros.
func TestLoggerTimeFormatHeader(t *testing.T) {
	for _, c := range []struct {
		format string
		layout string
		digits int  // fractional digits, 0 when the layout has none
		trim   bool // true when trailing zeros are dropped
	}{
		{"", "2006-01-02T15:04:05.000Z07:00", 3, false},
		{time.RFC3339, time.RFC3339, 0, false},
		{time.RFC3339Nano, time.RFC3339Nano, 9, true},
	} {
		for _, loc := range []*time.Location{nil, time.UTC, time.Local, time.FixedZone("UTC+7", 7*3600)} {
			var buf bytes.Buffer
			logger := Logger{TimeFormat: c.format, TimeLocation: loc, Writer: IOWriter{&buf}}
			trimmed := false
			for range 20000 {
				buf.Reset()
				logger.Info().Msg("x")
				var m map[string]string
				if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &m); err != nil {
					t.Fatalf("TimeFormat=%q TimeLocation=%v: bad json %q: %v", c.format, loc, buf.String(), err)
				}
				s := m[TimeKey]
				tm, err := time.Parse(time.RFC3339Nano, s)
				if err != nil {
					t.Fatalf("TimeFormat=%q TimeLocation=%v: %q is not a valid timestamp: %v", c.format, loc, s, err)
				}
				if want := tm.Format(c.layout); want != s {
					t.Fatalf("TimeFormat=%q TimeLocation=%v: header time %q, but time.Format renders it as %q", c.format, loc, s, want)
				}
				if c.digits > 0 {
					switch n := fractionDigits(s); {
					case !c.trim && n != c.digits:
						t.Fatalf("TimeFormat=%q TimeLocation=%v: expected %d fixed fractional digits, got %q", c.format, loc, c.digits, s)
					case c.trim && n >= 0 && n < c.digits:
						trimmed = true
					}
				}
			}
			if c.trim && !trimmed {
				t.Fatalf("TimeFormat=%q TimeLocation=%v: trailing-zero trimming was not exercised", c.format, loc)
			}
		}
	}
}

// TestLoggerTimeFormatHeaderDigits pins the clock through the timestamp cache
// to check the fractional digits of every cached format against time.Format,
// including the boundary values a live clock rarely hits.
func TestLoggerTimeFormatHeaderDigits(t *testing.T) {
	defer timestampCachePointer.Store(nil)
	nsecs := []int32{0, 1, 9, 10, 99, 100, 999999, 1000000, 99999, 100000, 100001, 120000000, 123456789, 500000000, 999999999}
	for range 20000 {
		nsecs = append(nsecs, rand.Int31n(1e9))
	}
	const sec = 1595759807
	for _, c := range []struct {
		format string
		layout string
	}{
		{"", "2006-01-02T15:04:05.000Z07:00"},
		{time.RFC3339, time.RFC3339},
		{time.RFC3339Nano, time.RFC3339Nano},
	} {
		var buf bytes.Buffer
		logger := Logger{TimeFormat: c.format, TimeLocation: time.UTC, Writer: IOWriter{&buf}}
		for _, nsec := range nsecs {
			timestampCachePointer.Store(&timestampCache{sec: sec, nsec: nsec})
			buf.Reset()
			logger.Info().Msg("")
			want := `{"` + TimeKey + `":"` + time.Unix(sec, int64(nsec)).UTC().Format(c.layout) + `"`
			if !strings.HasPrefix(buf.String(), want) {
				t.Fatalf("TimeFormat=%q nsec=%d: got %q, want prefix %q", c.format, nsec, buf.String(), want)
			}
		}
	}
}

func TestLoggerCategorizedLogLevels(t *testing.T) {
	var b bytes.Buffer
	logger := Logger{Level: DebugLevel, Writer: &IOWriter{Writer: &b}}

	// Categorized logger must be indepented of base logger
	cat1Logger := logger.Categorized("cat1")
	cat1Logger.SetLevel(TraceLevel)
	logger.Debug().Msg("logger debug here")
	cat1Logger.Debug().Msg("cat1Logger debug here")
	if !strings.Contains(b.String(), `"logger debug here"`) {
		t.Fatal("logger.Debug must be logged")
	}
	if !strings.Contains(b.String(), `"cat1Logger debug here"`) {
		t.Fatal("cat1Logger.Debug must be logged for ")
	}
	if !strings.Contains(b.String(), `"category":"cat1"`) {
		t.Fatal("cat1Logger.Debug is missing category")
	}

	// Changing loglevel on category must not change base logger
	b.Reset()
	cat1Logger.SetLevel(InfoLevel)
	logger.Debug().Msg("logger debug here")
	cat1Logger.Debug().Msg("cat1Logger debug here")
	if !strings.Contains(b.String(), `"logger debug here"`) {
		t.Fatal("logger.Debug must be logged")
	}
	if strings.Contains(b.String(), `"cat1Logger debug here"`) {
		t.Fatal("cat1Logger.Debug must be logged")
	}

	// Loglevel on other categorized logger has own loglevel
	b.Reset()
	cat2Logger := logger.Categorized("cat2")
	cat2Logger.SetLevel(TraceLevel)
	cat2Logger.Trace().Msg("cat2Logger trace here")
	if !strings.Contains(b.String(), `"cat2Logger trace here"`) {
		t.Fatal("logger.Debug for category cat2 must be logged")
	}
	if !strings.Contains(b.String(), `"category":"cat2"`) {
		t.Fatal("cat2Logger.Debug is missing category")
	}
}

func TestStdLogWriter(t *testing.T) {
	w := &stdLogWriter{
		Logger: Logger{
			Level:  InfoLevel,
			Writer: IOWriter{os.Stderr},
		},
	}

	fmt.Fprint(w, "hello from stdLog debug Print")
	fmt.Fprintln(w, "hello from stdLog debug Println")
	fmt.Fprintf(w, "hello from stdLog debug %s", "Printf")
}

func TestStdLogLogger(t *testing.T) {
	logger := Logger{
		Level:   DebugLevel,
		Caller:  -1,
		Context: NewContext(nil).Str("tag", "std_log").Value(),
		Writer:  &ConsoleWriter{ColorOutput: true, EndWithMessage: true},
	}

	stdLog := logger.Std("", stdLog.LstdFlags)
	stdLog.Print("hello from stdLog Print")
	stdLog.Println("hello from stdLog Println")
	stdLog.Printf("hello from stdLog %s", "Printf")

	stdLog = logger.Std("", 0)
	stdLog.Print("hello from stdLog Print")
	stdLog.Println("hello from stdLog Println")
	stdLog.Printf("hello from stdLog %s", "Printf")
}

func TestStdAdapterWriteErrors(t *testing.T) {
	writeErr := errors.New("write failed")
	logger := Logger{
		Level: InfoLevel,
		Writer: WriterFunc(func(e *Entry) (int, error) {
			if writeErr != nil {
				return 0, writeErr
			}
			return len(e.Value()), nil
		}),
	}
	std := logger.Std("", 0)
	handler := logger.Slog().WithGroup("group").With("key", "cfg_val").Handler()
	record := slog.NewRecord(time.Now(), slog.LevelInfo, "local_val", 0)
	p := []byte("local_val")

	if err := std.Output(1, "local_val"); !errors.Is(err, writeErr) {
		t.Errorf("Output returned %v, want %v", err, writeErr)
	}
	if n, err := std.Writer().Write(p); n != 0 || !errors.Is(err, writeErr) {
		t.Errorf("Write returned (%d, %v), want (0, %v)", n, err, writeErr)
	}
	if err := handler.Handle(context.Background(), record); !errors.Is(err, writeErr) {
		t.Errorf("Handle returned %v, want %v", err, writeErr)
	}

	writeErr = nil
	if n, err := std.Writer().Write(p); n != len(p) || err != nil {
		t.Errorf("Write returned (%d, %v), want (%d, nil)", n, err, len(p))
	}
	if err := handler.Handle(context.Background(), record); err != nil {
		t.Errorf("Handle after recovery returned %v", err)
	}
}

func TestStdSlogNormal(t *testing.T) {
	var logger *slog.Logger = (&Logger{
		Level:      InfoLevel,
		TimeField:  "date",
		TimeFormat: "2006-01-02",
		Caller:     1,
	}).Slog()

	logger.Info("hello from slog Info")
	logger.Warn("hello from slog Warn")
	logger.Error("hello from slog Error")
}

func TestStdSlogAttrs(t *testing.T) {
	var logger *slog.Logger = (&Logger{
		Level:      InfoLevel,
		TimeField:  "date",
		TimeFormat: "2006-01-02",
		Caller:     -1,
	}).Slog()

	sublogger := logger.With("logger_name", "sub_logger").WithGroup("g").With("everything", 42)
	sublogger.Info("hello from sub attr slog")
	logger.Info("hello from origin slog")
}

func TestStdSlogGroup(t *testing.T) {
	var logger *slog.Logger = (&Logger{
		Level:  InfoLevel,
		Caller: 1,
	}).Slog()

	logger1 := logger.WithGroup("g").With("1", "2").With("3", "4")
	logger1.Info("hello from group slog 1")
	logger1.Info("hello from group slog 2")

	logger2 := logger1.WithGroup("g1").With("a", "b").With("c", "d").
		WithGroup("g2").With("foo", "bar").With("bar", "foo").
		WithGroup("g3").With("x", 1).With("y", 2).With("z", 3)
	logger2.Info("hello from group slog 3")
	logger2.Info("hello from group slog 4")

	logger1.Info("hello from group slog 1")
	logger1.Info("hello from group slog 2")
}

// fractionDigits returns the number of fractional-second digits in a header
// time field, or -1 when it carries no fraction.
func fractionDigits(s string) int {
	_, after, ok := strings.Cut(s, ".")
	if !ok {
		return -1
	}
	rest := after
	if j := strings.IndexAny(rest, "Z+-"); j >= 0 {
		rest = rest[:j]
	}
	return len(rest)
}

// BenchmarkLoggerTimeFormat compares the built-in header fast path
// (TimeLocation nil/time.UTC/time.Local) with the time.AppendFormat fallback
// (any other TimeLocation) for the same TimeFormat layout.
func BenchmarkLoggerTimeFormat(b *testing.B) {
	fallback := time.FixedZone("UTC+7", 7*3600)
	for _, c := range []struct {
		name   string
		format string
		loc    *time.Location
	}{
		{"default", "", time.UTC},
		{"default_fallback", "", fallback},
		{"rfc3339", time.RFC3339, time.UTC},
		{"rfc3339_fallback", time.RFC3339, fallback},
		{"rfc3339nano", time.RFC3339Nano, time.UTC},
		{"rfc3339nano_fallback", time.RFC3339Nano, fallback},
	} {
		b.Run(c.name, func(b *testing.B) {
			logger := Logger{TimeFormat: c.format, TimeLocation: c.loc, Level: DebugLevel, Writer: IOWriter{io.Discard}}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				logger.Info().Str("foo", "bar").Msgf("hello %s", "world")
			}
		})
	}
}

func BenchmarkCategorizedLogger(b *testing.B) {
	logger := Logger{
		TimeFormat: TimeFormatUnix,
		Level:      DebugLevel,
		Writer:     IOWriter{io.Discard},
	}

	catLogger := logger.Categorized("one")
	catLogger.SetLevel(DebugLevel)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		catLogger.Debug().Str("foo", "bar").Msgf("hello %s", "world")
	}
}

func BenchmarkCategorizedLoggerBadUsage(b *testing.B) {
	logger := Logger{
		TimeFormat: TimeFormatUnix,
		Level:      DebugLevel,
		Writer:     IOWriter{io.Discard},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		logger.Categorized("one").Info().Str("foo", "bar").Msgf("hello %s", "world")
	}
}
