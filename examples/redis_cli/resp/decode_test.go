package resp

import (
	"strconv"
	"strings"
	"testing"
)

func TestDecoder_Decode(t *testing.T) {
	type args struct {
		p *Resp
	}
	tests := []struct {
		name    string
		input   string
		args    args
		wantErr bool
	}{
		{"simple", "+OK\r\n", args{&Resp{}}, false},
		{"error", "-ERR unknown command 'foobar'\r\n", args{&Resp{}}, false},
		{"integer", ":1000\r\n", args{&Resp{}}, false},
		{"bulk", "$7\r\nfoo\nbar\r\n", args{&Resp{}}, false},
		{"array", "*3\r\n$3\r\nfoo\r\n$-1\r\n$3\r\nbar\r\n", args{&Resp{}}, false},
		{"array-in-array", "*2\r\n*3\r\n:1\r\n:2\r\n:3\r\n*2\r\n+Foo\r\n-Bar\r\n", args{&Resp{}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := NewDecoder(strings.NewReader(tt.input), 1024)
			if err := d.Decode(tt.args.p); (err != nil) != tt.wantErr {
				t.Errorf("Decoder.Decode() error = %v, wantErr %v", err, tt.wantErr)
			} else {
				t.Logf("%s", strconv.Quote(tt.args.p.String()))
			}
		})
	}
}

func TestNullArrayRoundTrip(t *testing.T) {
	for _, wire := range []string{"*-1\r\n", "*0\r\n", "*2\r\n*-1\r\n*0\r\n"} {
		var r Resp
		if err := NewDecoder(strings.NewReader(wire), 64).Decode(&r); err != nil || r.String() != wire {
			t.Errorf("decode %q: %v, result %q", wire, err, r.String())
		}
	}
}

func TestInvalidOrTruncatedLengths(t *testing.T) {
	for _, wire := range []string{"*" + strconv.Itoa(int(^uint(0)>>1)) + "\r\n", "*-2\r\n", "$100000\r\nx", strings.Repeat("*1\r\n", 2048) + "+val\r\n"} {
		if err := NewDecoder(strings.NewReader(wire), 64).Decode(&Resp{}); err == nil {
			t.Error("accepted invalid length or nesting")
		}
	}
}

func TestValueOwnsBytes(t *testing.T) {
	data := []byte("abc")
	v := Bulk(data)
	copy(data, "xyz")
	var w strings.Builder
	if err := Encode(&w, v); err != nil || w.String() != "$3\r\nabc\r\n" {
		t.Errorf("result %q: %v", w.String(), err)
	}
}

func TestInvalidLines(t *testing.T) {
	for _, s := range []string{":oops\r\n", ":9223372036854775808\r\n", "+a\rb\r\n", "+123456789\r\n"} {
		if NewDecoder(strings.NewReader(s), 10).Decode(&Resp{}) == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, v := range []Value{Simple("a\nb"), Error("a\rb"), Uint64(1 << 63)} {
		if Encode(new(strings.Builder), v) == nil {
			t.Error("invalid value accepted")
		}
	}
}
