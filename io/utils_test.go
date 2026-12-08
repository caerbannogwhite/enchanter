package io

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"time"
)

const DELTA = 10e-16

func Roundtrip(n float64) (float64, error) {
	ibm := SasFloat{}
	err := ibm.FromIeee(n, binary.BigEndian)
	if err != nil {
		return 0, err
	}

	ieee, err := ibm.ToIeee(binary.BigEndian)
	if err != nil {
		return 0, err
	}

	u := math.Float64bits(ieee)
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, u)

	return ieee, nil
}

func Test_IoXpt_Overflow(t *testing.T) {
	ibm := SasFloat{}
	err := ibm.FromIeee(math.Pow(16, 63), binary.BigEndian)
	if err == nil || err.Error() != "cannot store magnitude more than ~ 16 ** 63 as IBM-format" {
		t.FailNow()
	}
}

func Test_IoXpt_Underflow(t *testing.T) {
	ibm := SasFloat{}
	err := ibm.FromIeee(math.Pow(16, -66), binary.BigEndian)
	if err == nil || err.Error() != "cannot store magnitude less than ~ 16 ** -65 as IBM-format" {
		t.FailNow()
	}
}

func Test_IoXpt_Nan(t *testing.T) {
	res, err := Roundtrip(math.NaN())
	if err != nil {
		t.Error(err.Error())
		t.FailNow()
	}

	if !math.IsNaN(res) {
		t.Errorf("%f != %f (actual)\n", res, math.NaN())
		t.FailNow()
	}
}

// SAS can label a missing value with a letter or an underscore. It is read as a NaN
// that has the label, so it is written with the same label again.
func Test_IoXpt_SpecialMissingValues(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
		for _, label := range []byte(".ABCDEFGHIJKLMNOPQRSTUVWXYZ_") {
			file := make(SasFloat, 8)
			order.PutUint64(file, uint64(label)<<56)

			v, err := file.ToIeee(order)
			if err != nil || !math.IsNaN(v) || IsIbmSpecialMissingValue(v) != (label != '.') {
				t.Errorf("%v, label %c: got %v, has a label %v, error %v", order, label, v, IsIbmSpecialMissingValue(v), err)
			}

			back := SasFloat{}
			if err := back.FromIeee(v, order); err != nil || !bytes.Equal(back, file) {
				t.Errorf("%v, label %c: expected the bytes %v, got %v, error %v", order, label, file, back, err)
			}
		}
	}

	for _, v := range []float64{math.NaN(), -math.NaN(), 0, 1, 131072, math.Inf(1)} {
		if IsIbmSpecialMissingValue(v) {
			t.Errorf("%v has no label", v)
		}
	}
}

// Every number that the format can hold is written as this number. The numbers 131072,
// 8589934592 and others had the bits of a missing value with a label, and were written
// as one.
func Test_IoXpt_PowersOfTwo(t *testing.T) {
	for exponent := -260; exponent <= 248; exponent++ {
		for _, sign := range []float64{1, -1, 1.5} {
			v := math.Ldexp(sign, exponent)
			if got, err := Roundtrip(v); err != nil || got != v {
				t.Errorf("%v (2 to the power of %d): got %v, error %v", v, exponent, got, err)
			}
		}
	}
}

func Test_IoXpt_Zero(t *testing.T) {
	res, err := Roundtrip(0)
	if err != nil {
		t.Error(err.Error())
		t.FailNow()
	}

	if math.Abs(res-0) > DELTA {
		t.Errorf("%f != %f (actual)\n", res, 0.0)
		t.FailNow()
	}
}

func Test_IoXpt_SmallMagnitudeIntegers(t *testing.T) {
	for i := -1000; i < 1000; i++ {
		res, err := Roundtrip(float64(i))
		if err != nil {
			t.Error(err.Error())
			t.FailNow()
		}

		if math.Abs(res-float64(i)) > DELTA {
			t.Errorf("%f != %f (actual)\n", res, float64(i))
			t.FailNow()
		}
	}
}

func Test_IoXpt_LargeMagnitudeFloats(t *testing.T) {
	n := int(1e9)
	for i := n; i < n+100; i++ {
		res, err := Roundtrip(float64(i))
		if err != nil {
			t.Error(err.Error())
			t.FailNow()
		}

		if math.Abs(res-float64(i)) > DELTA {
			t.Errorf("%f != %f (actual)\n", res, float64(i))
			t.FailNow()
		}
	}
}

func Test_IoXpt_LargeMagnitudeFloatsWithFraction(t *testing.T) {
	offset := 1e9
	for i := 0; i < 100; i++ {
		x := (float64(i) / 1e9) + offset
		res, err := Roundtrip(x)
		if err != nil {
			t.Error(err.Error())
			t.FailNow()
		}

		if math.Abs(res-x) > DELTA {
			t.Errorf("%f != %f (actual)\n", res, x)
			t.FailNow()
		}
	}
}

func Test_IoXpt_SmallMagnitudeFloats(t *testing.T) {
	for i := -20; i < 20; i++ {
		v := float64(i) / 1.0e3
		res, err := Roundtrip(v)
		if err != nil {
			t.Error(err.Error())
			t.FailNow()
		}

		if math.Abs(res-v) > DELTA {
			t.Errorf("%f != %f (actual)\n", res, v)
			t.FailNow()
		}
	}
}

func Test_IoXpt_VerySmallMagnitudeFloats(t *testing.T) {
	for i := -20; i < 20; i++ {
		v := float64(i) / 1.0e6
		res, err := Roundtrip(v)
		if err != nil {
			t.Error(err.Error())
			t.FailNow()
		}

		if math.Abs(res-v) > DELTA {
			t.Errorf("%f != %f (actual)\n", res, v)
			t.FailNow()
		}
	}
}

func Test_IoXpt_VeryVerySmallMagnitudeFloats(t *testing.T) {
	for i := -20; i < 20; i++ {
		v := float64(i) / 1.0e9
		res, err := Roundtrip(v)
		if err != nil {
			t.Error(err.Error())
			t.FailNow()
		}

		if math.Abs(res-v) > DELTA {
			t.Errorf("%f != %f (actual)\n", res, v)
			t.FailNow()
		}
	}
}

func Test_SasNumericToDate(t *testing.T) {

	// 2024-11-20 00:00:00 +0000 UTC 23700
	date := sasNumericToDate(23700)
	if date.Year() != 2024 || date.Month() != 11 || date.Day() != 20 {
		t.Errorf("%v != %v (actual)\n", date, time.Date(2024, 11, 20, 0, 0, 0, 0, time.UTC))
		t.FailNow()
	}

	// 2024-03-18 00:00:00 +0000 UTC 23453
	date = sasNumericToDate(23453)
	if date.Year() != 2024 || date.Month() != 3 || date.Day() != 18 {
		t.Errorf("%v != %v (actual)\n", date, time.Date(2024, 3, 18, 0, 0, 0, 0, time.UTC))
		t.FailNow()
	}

	// 2025-02-21 00:00:00 +0000 UTC 23793
	date = sasNumericToDate(23793)
	if date.Year() != 2025 || date.Month() != 2 || date.Day() != 21 {
		t.Errorf("%v != %v (actual)\n", date, time.Date(2025, 2, 21, 0, 0, 0, 0, time.UTC))
		t.FailNow()
	}
}

func Test_SasDateToNumeric(t *testing.T) {
	// 2024-11-20 00:00:00 +0000 UTC 23700
	date := time.Date(2024, 11, 20, 0, 0, 0, 0, time.UTC)
	numeric := sasDateToNumeric(date)
	if numeric != 23700 {
		t.Errorf("%d != %d (actual)\n", numeric, 23700)
		t.FailNow()
	}

	// 2024-03-18 00:00:00 +0000 UTC 23453
	date = time.Date(2024, 3, 18, 0, 0, 0, 0, time.UTC)
	numeric = sasDateToNumeric(date)
	if numeric != 23453 {
		t.Errorf("%d != %d (actual)\n", numeric, 23453)
		t.FailNow()
	}

	// 2025-02-21 00:00:00 +0000 UTC 23793
	date = time.Date(2025, 2, 21, 0, 0, 0, 0, time.UTC)
	numeric = sasDateToNumeric(date)
	if numeric != 23793 {
		t.Errorf("%d != %d (actual)\n", numeric, 23793)
		t.FailNow()
	}
}
