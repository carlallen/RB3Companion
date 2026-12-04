package rb3net

import "testing"

func TestParseScore(t *testing.T) {
	payload := []byte{
		0x00, 0x06, 0x4A, 0x99, // total 412313
		0x00, 0x00, 0x00, 0x00,
		0x00, 0x01, 0x86, 0xA0, // member 1: 100000
		0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
		0x05, // band stars
	}
	s, ok := parseScore(payload)
	if !ok || s.Total != 412313 || s.Members[1] != 100000 || s.Stars != 5 || s.HasMemberStars {
		t.Fatalf("21-byte parseScore = %+v, %v", s, ok)
	}

	s, ok = parseScore(append(payload, 0, 6, 0, 0))
	if !ok || !s.HasMemberStars || s.MemberStars != [4]byte{0, 6, 0, 0} {
		t.Fatalf("25-byte parseScore = %+v, %v", s, ok)
	}

	if _, ok := parseScore(payload[:20]); ok {
		t.Fatal("parseScore accepted a short payload")
	}
}
