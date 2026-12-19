package spake2

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"testing"

	"filippo.io/edwards25519"
)

var update = flag.Bool("update", false, "rewrite testdata/vectors.json")

func inPrimeOrderSubgroup(p *edwards25519.Point) bool {
	minusOne := edwards25519.NewScalar().Negate(scalarOne())
	q := new(edwards25519.Point).ScalarMult(minusOne, p) // [L-1]P
	q.Add(q, p)                                          // [L]P
	return q.Equal(edwards25519.NewIdentityPoint()) == 1
}

func scalarOne() *edwards25519.Scalar {
	b := make([]byte, 32)
	b[0] = 1
	s, _ := edwards25519.NewScalar().SetCanonicalBytes(b)
	return s
}

func TestConstantsInSubgroup(t *testing.T) {
	if !inPrimeOrderSubgroup(M) || !inPrimeOrderSubgroup(N) {
		t.Fatal("M or N not in the prime-order subgroup")
	}
}

func run(t *testing.T, pwA, pwB string) (*Keys, *Keys) {
	idA, idB := []byte("alice"), []byte("bob")
	a, err := Start(RoleA, []byte(pwA))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Start(RoleB, []byte(pwB))
	if err != nil {
		t.Fatal(err)
	}
	ka, err := a.Finish(b.Message(), idA, idB)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := b.Finish(a.Message(), idA, idB)
	if err != nil {
		t.Fatal(err)
	}
	return ka, kb
}

func TestSamePassword(t *testing.T) {
	ka, kb := run(t, "1234-5678", "1234-5678")
	if err := ka.Verify(kb.Confirmation()); err != nil {
		t.Fatal(err)
	}
	if err := kb.Verify(ka.Confirmation()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ka.Ke, kb.Ke) || len(ka.Ke) != 16 {
		t.Fatal("keys differ")
	}
}

func TestWrongPassword(t *testing.T) {
	ka, kb := run(t, "1234-5678", "1234-5679")
	if ka.Verify(kb.Confirmation()) == nil || kb.Verify(ka.Confirmation()) == nil {
		t.Fatal("confirmation passed with wrong password")
	}
}

func TestRejectsDegenerateAndGarbage(t *testing.T) {
	a, _ := Start(RoleA, []byte("pw"))
	// peer = w*N (+ a small-order point) makes K the identity: must abort.
	wN := new(edwards25519.Point).ScalarMult(Password([]byte("pw")), N)
	if _, err := a.Finish(wN.Bytes(), nil, nil); err == nil {
		t.Fatal("degenerate element accepted")
	}
	order2, _ := hex.DecodeString("ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f")
	p2, err := new(edwards25519.Point).SetBytes(order2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Finish(new(edwards25519.Point).Add(wN, p2).Bytes(), nil, nil); err == nil {
		t.Fatal("degenerate element with torsion accepted")
	}
	if _, err := a.Finish([]byte{1, 2, 3}, nil, nil); err == nil {
		t.Fatal("garbage accepted")
	}
}

type vector struct {
	Password, IDA, IDB, X, Y          string
	W, PA, PB, Ke, ConfirmA, ConfirmB string
}

func scalarFrom(seed byte) *edwards25519.Scalar {
	b := bytes.Repeat([]byte{seed}, 64)
	s, _ := edwards25519.NewScalar().SetUniformBytes(b)
	return s
}

func makeVector(pw, idA, idB string, xs, ys byte) vector {
	w := Password([]byte(pw))
	x, y := scalarFrom(xs), scalarFrom(ys)
	a := start(RoleA, w, x)
	b := start(RoleB, w, y)
	ka, _ := a.Finish(b.Message(), []byte(idA), []byte(idB))
	kb, _ := b.Finish(a.Message(), []byte(idA), []byte(idB))
	h := hex.EncodeToString
	return vector{
		Password: pw, IDA: h([]byte(idA)), IDB: h([]byte(idB)), X: h(x.Bytes()), Y: h(y.Bytes()),
		W: h(wBytes(w)), PA: h(a.Message()), PB: h(b.Message()), Ke: h(ka.Ke),
		ConfirmA: h(ka.Confirmation()), ConfirmB: h(kb.Confirmation()),
	}
}

// TestVectors pins the exact outputs so the TypeScript and mobile ports can
// be checked against testdata/vectors.json. X and Y are little-endian
// scalars; W is big-endian as encoded in the transcript.
func TestVectors(t *testing.T) {
	got := []vector{
		makeVector("1234-5678", "alice", "bob", 1, 2),
		makeVector("", "", "", 3, 4),
		makeVector("8765-4321", "device-a", "device-b", 5, 6),
	}
	b, _ := json.MarshalIndent(got, "", "  ")
	b = append(b, '\n')
	if *update {
		if err := os.WriteFile("testdata/vectors.json", b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, want) {
		t.Fatal("output differs from testdata/vectors.json")
	}
	for _, v := range got {
		if v.ConfirmA == v.ConfirmB {
			t.Fatal("confirmations should differ")
		}
	}
}
