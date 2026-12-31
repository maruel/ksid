// Copyright 2026 Marc-Antoine Ruel. All rights reserved.
// Use of this source code is governed under the Apache License, Version 2.0
// that can be found in the LICENSE file.

package ksid

import (
	"encoding"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"maps"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

//nolint:paralleltest // Rewinds the shared ID generator state, which parallel NewID callers observe.
func TestNewID(t *testing.T) {
	t.Run("generates non-zero ID", func(t *testing.T) {
		id := NewID()
		if id == 0 {
			t.Error("NewID returned zero")
		}
	})

	t.Run("monotonic ordering", func(t *testing.T) {
		ids := make([]ID, 1000)
		for i := range ids {
			ids[i] = NewID()
		}

		for i := 1; i < len(ids); i++ {
			if ids[i] <= ids[i-1] {
				t.Errorf("ID[%d] = %d <= ID[%d] = %d (not monotonic)", i, ids[i], i-1, ids[i-1])
			}
		}
	})

	t.Run("slice overflow uses the next interval", func(t *testing.T) {
		future := setIDState(t)
		idMu.Lock()
		idSlice = sliceMask
		idMu.Unlock()
		if id := NewID(); id.Slice() != 0 || uint64(id>>15) != future+1 {
			t.Errorf("NewID() = interval %d slice %d, want interval %d slice 0", id>>15, id.Slice(), future+1)
		}
	})

	t.Run("clock behind last interval", func(t *testing.T) {
		// A wall clock step back, or a fake clock such as testing/synctest,
		// must not reissue IDs from an interval already used.
		future := setIDState(t)
		prev := newIDFromParts(future, 0)
		for i := range 2 * (sliceMask + 1) {
			id := NewID()
			if id <= prev {
				t.Fatalf("ID[%d] = %d <= %d (not monotonic)", i, id, prev)
			}
			prev = id
		}
	})

	t.Run("slice increments within interval", func(t *testing.T) {
		future := setIDState(t)
		for _, slice := range []int{1, 2, 3} {
			if id := NewID(); uint64(id>>15) != future || id.Slice() != slice {
				t.Fatalf("NewID() = interval %d slice %d, want interval %d slice %d", id>>15, id.Slice(), future, slice)
			}
		}
	})
}

func TestIDInterval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		offset int64
		want   uint64
	}{
		{-10, 0},
		{0, 0},
		{9, 0},
		{10, 1},
	} {
		if got := idInterval(time.UnixMicro(epoch*10 + tc.offset)); got != tc.want {
			t.Errorf("interval at epoch %+d µs = %d, want %d", tc.offset, got, tc.want)
		}
	}
}

func TestID(t *testing.T) {
	t.Parallel()

	t.Run("String", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name      string
				id        ID
				wantLen   int    // -1 means check <= idEncodedLen
				wantExact string // empty means check is non-empty
			}{
				{"zero ID returns zero char", 0, 1, "0"},
				{"small ID has compact encoding", 1, -1, ""},
				{"max ID has full length", ID(^uint64(0) >> 1), idEncodedLen, ""}, // Max positive value
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					got := tt.id.String()
					if tt.wantExact != "" && got != tt.wantExact {
						t.Errorf("String() = %q, want %q", got, tt.wantExact)
					}
					if tt.wantLen > 0 && len(got) != tt.wantLen {
						t.Errorf("String() length = %d, want %d", len(got), tt.wantLen)
					}
					if tt.wantLen == -1 && len(got) > idEncodedLen {
						t.Errorf("String() length = %d, want <= %d", len(got), idEncodedLen)
					}
				})
			}
		})

		t.Run("lexicographic order", func(t *testing.T) {
			t.Parallel()

			ids := make([]ID, 100)
			for i := range ids {
				ids[i] = NewID()
			}

			encoded := make([]string, len(ids))
			for i, id := range ids {
				encoded[i] = id.String()
			}

			sortedEncoded := make([]string, len(encoded))
			copy(sortedEncoded, encoded)
			sort.Strings(sortedEncoded)

			for i := range encoded {
				if encoded[i] != sortedEncoded[i] {
					t.Errorf("Lexicographic order mismatch at %d: got %s, want %s", i, sortedEncoded[i], encoded[i])
				}
			}
		})
	})

	t.Run("MarshalJSON", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name string
				id   ID
				want string
			}{
				{"zero ID", 0, `"0"`},
				{"small ID", 1, `"2"`},        // ID 1 encodes to "2" in base32 hex
				{"generated ID", NewID(), ""}, // Will verify round-trip
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					got, err := tt.id.MarshalJSON()
					if err != nil {
						t.Fatalf("MarshalJSON error: %v", err)
					}
					if tt.want != "" && string(got) != tt.want {
						t.Errorf("MarshalJSON() = %s, want %s", got, tt.want)
					}
					// Verify it's valid JSON string
					var s string
					if err := json.Unmarshal(got, &s); err != nil {
						t.Errorf("MarshalJSON produced invalid JSON: %v", err)
					}
				})
			}
		})

		t.Run("round trip", func(t *testing.T) {
			t.Parallel()

			original := NewID()
			data, err := json.Marshal(original)
			if err != nil {
				t.Fatalf("Marshal error: %v", err)
			}
			var decoded ID
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal error: %v", err)
			}
			if decoded != original {
				t.Errorf("Round trip failed: got %d, want %d", decoded, original)
			}
		})
	})

	t.Run("UnmarshalJSON", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input string
				want  ID
			}{
				{"zero ID zero char", `"0"`, 0},
				{"zero ID empty", `""`, 0},
				{"small ID", `"2"`, 1}, // "2" decodes to ID 1 in base32 hex
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					var got ID
					if err := got.UnmarshalJSON([]byte(tt.input)); err != nil {
						t.Fatalf("UnmarshalJSON error: %v", err)
					}
					if got != tt.want {
						t.Errorf("UnmarshalJSON() = %d, want %d", got, tt.want)
					}
				})
			}
		})

		t.Run("errors", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input string
			}{
				{"JSON number instead of string", `123`},     // Valid JSON but wrong type
				{"JSON object instead of string", `{"a":1}`}, // Valid JSON but wrong type
				{"invalid ID too long", `"ABCDEFGHIJKLMNO"`}, // 15 chars > 13 max
				{"invalid ID character", `"!!!"`},
				{"invalid high byte character", `"` + string([]byte{200}) + `"`},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					var id ID
					if err := json.Unmarshal([]byte(tt.input), &id); err == nil {
						t.Error("expected error, got nil")
					}
				})
			}
		})
	})

	t.Run("MarshalJSONTo", func(t *testing.T) {
		t.Parallel()

		var _ jsonv2.MarshalerTo = ID(0)

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input map[ID]ID
				want  string
			}{
				{"short IDs", map[ID]ID{1: 10}, `{"2":"K"}`},
				{"zero and full width", map[ID]ID{0: 1<<63 - 1}, `{"0":"FVVVVVVVVVVVU"}`},
			}
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					got, err := jsonv2.Marshal(tt.input)
					if err != nil {
						t.Fatal(err)
					}
					if string(got) != tt.want {
						t.Errorf("Marshal() = %s, want %s", got, tt.want)
					}
				})
			}
		})
	})

	t.Run("UnmarshalJSONFrom", func(t *testing.T) {
		t.Parallel()

		var _ jsonv2.UnmarshalerFrom = (*ID)(nil)

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			t.Run("map keys and values", func(t *testing.T) {
				t.Parallel()

				want := map[ID]ID{1: 10}
				var got map[ID]ID
				if err := jsonv2.Unmarshal([]byte(`{"\u0032":"k"}`), &got); err != nil {
					t.Fatal(err)
				}
				if !maps.Equal(got, want) {
					t.Errorf("Unmarshal() = %v, want %v", got, want)
				}
			})

			t.Run("null resets the ID", func(t *testing.T) {
				t.Parallel()

				id := NewID()
				if err := jsonv2.Unmarshal([]byte("null"), &id); err != nil {
					t.Fatal(err)
				}
				if id != 0 {
					t.Errorf("Unmarshal(null) = %d, want 0", id)
				}
			})
		})

		t.Run("errors", func(t *testing.T) {
			t.Parallel()

			for _, input := range []string{`123`, `{"id":"2"}`, `"W"`, `"\u00"`} {
				t.Run(input, func(t *testing.T) {
					t.Parallel()

					want := NewID()
					id := want
					if err := jsonv2.Unmarshal([]byte(input), &id); err == nil {
						t.Errorf("Unmarshal(%s) succeeded, want error", input)
					}
					if id != want {
						t.Errorf("Unmarshal(%s) changed the ID to %v, want %v", input, id, want)
					}
				})
			}
		})
	})

	t.Run("IsZero", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name string
				id   ID
				want bool
			}{
				{"zero ID", 0, true},
				{"non-zero ID", 1, false},
				{"generated ID", NewID(), false},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					if got := tt.id.IsZero(); got != tt.want {
						t.Errorf("IsZero() = %v, want %v", got, tt.want)
					}
				})
			}
		})
	})

	t.Run("Parse", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input string
				want  ID
			}{
				{"empty string", "", 0},
				{"zero char", "0", 0},
				{"small ID encoded", "2", 1}, // "2" decodes to ID 1 in base32 hex
				{"lowercase supported", "v", 15},
				{"mixed case supported", "1a2b", 21541},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					got, err := Parse(tt.input)
					if err != nil {
						t.Fatalf("Parse error: %v", err)
					}
					if got != tt.want {
						t.Errorf("Parse() = %d, want %d", got, tt.want)
					}
				})
			}
		})

		t.Run("round trip", func(t *testing.T) {
			t.Parallel()

			// Test round-trip for various IDs
			ids := []ID{0, 1, 100, NewID(), ID(1 << 30), ID(1 << 60)}
			for _, original := range ids {
				encoded := original.String()
				decoded, err := Parse(encoded)
				if err != nil {
					t.Fatalf("Parse(%q) error: %v", encoded, err)
				}
				if decoded != original {
					t.Errorf("Round trip failed for %d: encoded=%q, decoded=%d", original, encoded, decoded)
				}
			}
		})

		t.Run("errors", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input string
			}{
				{"too long", "ABCDEFGHIJKLMNO"}, // 15 chars > 13 max
				{"invalid char low", "!!!"},
				{"invalid char dash", "-"},
				{"invalid char high", string([]byte{200})},
				{"mixed valid invalid", "ABC!DEF"},
				{"invalid char W", "W"},
				{"invalid char Z", "Z"},
			}
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					_, err := Parse(tt.input)
					if err == nil {
						t.Error("expected error, got nil")
					}
				})
			}
		})
	})

	t.Run("Time", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			before := time.Now()
			id := NewID()
			after := time.Now()

			idTime := id.Time()
			// Truncate to 10µs resolution
			if idTime.Before(before.Truncate(10 * time.Microsecond)) {
				t.Errorf("ID time %v is before creation time %v", idTime, before)
			}
			if idTime.After(after.Add(10 * time.Microsecond)) {
				t.Errorf("ID time %v is after creation time %v", idTime, after)
			}
		})

		t.Run("zero ID time", func(t *testing.T) {
			t.Parallel()

			id := ID(0)
			idTime := id.Time()
			// Zero ID should return epoch time (2026-01-01 00:00:00 UTC)
			expectedEpoch := time.UnixMicro(epoch * 10)
			if !idTime.Equal(expectedEpoch) {
				t.Errorf("Zero ID time = %v, want epoch %v", idTime, expectedEpoch)
			}
		})
	})

	t.Run("Slice", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name string
				id   ID
				want int
			}{
				{"zero ID", 0, 0},
				{"constructed ID slice 0", newIDFromParts(0, 0), 0},
				{"constructed ID slice 1234", newIDFromParts(0, 1234), 1234},
				{"constructed ID slice max", newIDFromParts(0, sliceMask), sliceMask},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					if got := tt.id.Slice(); got != tt.want {
						t.Errorf("Slice() = %d, want %d", got, tt.want)
					}
				})
			}
		})
	})

	t.Run("Compare", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			id1 := ID(100)
			id2 := ID(200)
			id3 := ID(100)

			tests := []struct {
				name string
				a, b ID
				want int
			}{
				{"equal", id1, id3, 0},
				{"less than", id1, id2, -1},
				{"greater than", id2, id1, 1},
				{"zero compare", ID(0), ID(0), 0},
				{"zero less than", ID(0), ID(1), -1},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					if got := tt.a.Compare(tt.b); got != tt.want {
						t.Errorf("Compare() = %d, want %d", got, tt.want)
					}
				})
			}
		})

		t.Run("ordering with generated IDs", func(t *testing.T) {
			t.Parallel()

			id1 := NewID()
			id2 := NewID()

			if id1.Compare(id1) != 0 { //nolint:gocritic // Intentional self-comparison test
				t.Error("Compare(self) != 0")
			}
			if id1.Compare(id2) >= 0 {
				t.Error("Earlier ID should be less than later ID")
			}
			if id2.Compare(id1) <= 0 {
				t.Error("Later ID should be greater than earlier ID")
			}
		})
	})

	t.Run("AppendText", func(t *testing.T) {
		t.Parallel()

		var _ encoding.TextAppender = ID(0)

		tests := []struct {
			name string
			id   ID
			want string
		}{
			{"zero ID", 0, "0"},
			{"maximum ID", 1<<64 - 1, "VVVVVVVVVVVVU"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				got, err := tt.id.AppendText(nil)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != tt.want {
					t.Errorf("AppendText(nil) = %q, want %q", got, tt.want)
				}
			})
		}

		t.Run("preserves prefix in a reusable buffer", func(t *testing.T) {
			t.Parallel()

			buf := [3]byte{'i', '='}
			got, err := ID(1).AppendText(buf[:2])
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != "i=2" {
				t.Fatalf("AppendText(%q) = %q, want %q", "i=", got, "i=2")
			}
			if &got[0] != &buf[0] {
				t.Error("AppendText did not reuse the supplied buffer")
			}
		})
	})

	t.Run("MarshalText", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name string
				id   ID
				want string
			}{
				{"zero ID", 0, "0"},
				{"small ID", 1, "2"},
				{"full-width ID", 1<<63 - 1, "FVVVVVVVVVVVU"},
				{"generated ID", NewID(), ""},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					got, err := tt.id.MarshalText()
					if err != nil {
						t.Fatalf("MarshalText error: %v", err)
					}
					if tt.want != "" && string(got) != tt.want {
						t.Errorf("MarshalText() = %q, want %q", got, tt.want)
					}
				})
			}
		})

		t.Run("round trip", func(t *testing.T) {
			t.Parallel()

			original := NewID()
			data, err := original.MarshalText()
			if err != nil {
				t.Fatalf("MarshalText error: %v", err)
			}
			var decoded ID
			if err := decoded.UnmarshalText(data); err != nil {
				t.Fatalf("UnmarshalText error: %v", err)
			}
			if decoded != original {
				t.Errorf("Round trip failed: got %d, want %d", decoded, original)
			}
		})

		t.Run("map key JSON encoding", func(t *testing.T) {
			t.Parallel()

			id1 := NewID()
			id2 := NewID()

			m := map[ID]string{
				id1: "first",
				id2: "second",
			}

			data, err := json.Marshal(m)
			if err != nil {
				t.Fatalf("Marshal map error: %v", err)
			}

			var decoded map[ID]string
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal map error: %v", err)
			}

			if decoded[id1] != "first" {
				t.Errorf("decoded[id1] = %q, want %q", decoded[id1], "first")
			}
			if decoded[id2] != "second" {
				t.Errorf("decoded[id2] = %q, want %q", decoded[id2], "second")
			}
		})
	})

	t.Run("UnmarshalText", func(t *testing.T) {
		t.Parallel()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input string
				want  ID
			}{
				{"zero char", "0", 0},
				{"empty string", "", 0},
				{"small ID", "2", 1},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					var got ID
					if err := got.UnmarshalText([]byte(tt.input)); err != nil {
						t.Fatalf("UnmarshalText error: %v", err)
					}
					if got != tt.want {
						t.Errorf("UnmarshalText() = %d, want %d", got, tt.want)
					}
				})
			}
		})

		t.Run("errors", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input string
			}{
				{"invalid ID too long", "ABCDEFGHIJKLMNO"},
				{"invalid character", "!!!"},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					var id ID
					if err := id.UnmarshalText([]byte(tt.input)); err == nil {
						t.Error("expected error, got nil")
					}
				})
			}
		})
	})
}

//nolint:paralleltest // Reconfigures the shared ID generator instance, which parallel NewID callers observe.
func TestInitIDSlice(t *testing.T) {
	t.Run("valid configurations", func(t *testing.T) {
		setIDState(t)
		tests := []struct {
			name           string
			instance       int
			totalInstances int
		}{
			{"single instance", 0, 1},
			{"two instances first", 0, 2},
			{"two instances second", 1, 2},
			{"three instances", 2, 3},
			{"max instances", sliceMask, sliceMask + 1},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if err := InitIDSlice(tt.instance, tt.totalInstances); err != nil {
					t.Errorf("InitIDSlice(%d, %d) error: %v", tt.instance, tt.totalInstances, err)
				}
			})
		}
	})

	t.Run("errors", func(t *testing.T) {
		tests := []struct {
			name           string
			instance       int
			totalInstances int
		}{
			{"negative instance", -1, 3},
			{"instance >= total", 3, 3},
			{"zero total", 0, 0},
			{"negative total", 0, -1},
			{"total exceeds max", 0, sliceMask + 2},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if err := InitIDSlice(tt.instance, tt.totalInstances); err == nil {
					t.Errorf("InitIDSlice(%d, %d) expected error, got nil", tt.instance, tt.totalInstances)
				}
			})
		}
	})

	t.Run("partitions slice space within the same clock tick", func(t *testing.T) {
		future := setIDState(t)
		NewID() // Issue a slice in the default partition before configuring the instance.
		if err := InitIDSlice(2, 3); err != nil {
			t.Fatal(err)
		}
		for _, slice := range []int{2, 5, 8} {
			if id := NewID(); uint64(id>>15) != future+1 || id.Slice() != slice {
				t.Fatalf("NewID() = interval %d slice %d, want interval %d slice %d", id>>15, id.Slice(), future+1, slice)
			}
		}
	})
}

func TestIDList(t *testing.T) {
	t.Parallel()

	t.Run("UnmarshalText", func(t *testing.T) {
		t.Parallel()

		id1 := NewID()
		id2 := NewID()
		id3 := NewID()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input string
				want  IDList
			}{
				{"empty string", "", nil},
				{"single ID", id1.String(), IDList{id1}},
				{"multiple IDs", id1.String() + "," + id2.String() + "," + id3.String(), IDList{id1, id2, id3}},
				{"with spaces", id1.String() + " , " + id2.String(), IDList{id1, id2}},
				{"trailing comma", id1.String() + ",", IDList{id1}},
				{"leading comma", "," + id1.String(), IDList{id1}},
				{"empty parts skipped", id1.String() + ",," + id2.String(), IDList{id1, id2}},
				{"zero IDs skipped", id1.String() + ",0," + id2.String(), IDList{id1, id2}},
				{"lowercase supported", strings.ToLower(id1.String()) + "," + id2.String(), IDList{id1, id2}},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					var got IDList
					if err := got.UnmarshalText([]byte(tt.input)); err != nil {
						t.Fatalf("UnmarshalText error: %v", err)
					}
					if len(got) != len(tt.want) {
						t.Fatalf("UnmarshalText() len = %d, want %d", len(got), len(tt.want))
					}
					for i := range got {
						if got[i] != tt.want[i] {
							t.Errorf("UnmarshalText()[%d] = %v, want %v", i, got[i], tt.want[i])
						}
					}
				})
			}
		})

		t.Run("errors", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name  string
				input string
			}{
				{"invalid ID", "ABC,invalid!!!,DEF"},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					var list IDList
					if err := list.UnmarshalText([]byte(tt.input)); err == nil {
						t.Error("expected error, got nil")
					}
				})
			}
		})
	})

	t.Run("MarshalText", func(t *testing.T) {
		t.Parallel()

		id1 := NewID()
		id2 := NewID()
		id3 := NewID()

		t.Run("valid", func(t *testing.T) {
			t.Parallel()

			tests := []struct {
				name string
				list IDList
				want string
			}{
				{"nil list", nil, ""},
				{"empty list", IDList{}, ""},
				{"single ID", IDList{id1}, id1.String()},
				{"multiple IDs", IDList{id1, id2, id3}, id1.String() + "," + id2.String() + "," + id3.String()},
			}

			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					got, err := tt.list.MarshalText()
					if err != nil {
						t.Fatalf("MarshalText error: %v", err)
					}
					if string(got) != tt.want {
						t.Errorf("MarshalText() = %q, want %q", got, tt.want)
					}
				})
			}
		})

		t.Run("round trip", func(t *testing.T) {
			t.Parallel()

			original := IDList{id1, id2, id3}
			data, err := original.MarshalText()
			if err != nil {
				t.Fatalf("MarshalText error: %v", err)
			}
			var decoded IDList
			if err := decoded.UnmarshalText(data); err != nil {
				t.Fatalf("UnmarshalText error: %v", err)
			}
			if len(decoded) != len(original) {
				t.Fatalf("Round trip len = %d, want %d", len(decoded), len(original))
			}
			for i := range decoded {
				if decoded[i] != original[i] {
					t.Errorf("Round trip[%d] = %v, want %v", i, decoded[i], original[i])
				}
			}
		})
	})
}

func BenchmarkID(b *testing.B) {
	b.ReportAllocs()
	b.Run("ksid-gen", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			NewID()
		}
	})

	b.Run("uuidv4-gen", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = uuid.NewRandom()
		}
	})

	b.Run("uuidv7-gen", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = uuid.NewV7()
		}
	})

	b.Run("ksid-encode", func(b *testing.B) {
		id := NewID()
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			_ = id.String()
		}
	})

	b.Run("AppendText", func(b *testing.B) {
		id := NewID()
		var buf [idEncodedLen]byte
		b.ReportAllocs()
		for b.Loop() {
			_, _ = id.AppendText(buf[:0])
		}
	})

	b.Run("uuid-encode", func(b *testing.B) {
		u := uuid.New()
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			_ = u.String()
		}
	})

	b.Run("ksid-decode", func(b *testing.B) {
		id := NewID()
		s := id.String()
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			_, _ = Parse(s)
		}
	})

	b.Run("uuid-decode", func(b *testing.B) {
		u := uuid.New()
		s := u.String()
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			_, _ = uuid.Parse(s)
		}
	})
}

// setIDState makes the last issued interval an hour ahead of the wall clock,
// with the slice at the start of that interval, and restores the generator
// state on cleanup. It returns the last issued interval.
func setIDState(t *testing.T) uint64 {
	idMu.Lock()
	defer idMu.Unlock()
	oldLastT, oldSlice, oldInstance, oldTotal := idLastT10us, idSlice, idInstance, idTotalInstances
	t.Cleanup(func() {
		idMu.Lock()
		defer idMu.Unlock()
		idLastT10us, idSlice, idInstance, idTotalInstances = oldLastT, oldSlice, oldInstance, oldTotal
	})
	idLastT10us = idInterval(time.Now().Add(time.Hour))
	idSlice, idInstance, idTotalInstances = 0, 0, 1
	return idLastT10us
}
