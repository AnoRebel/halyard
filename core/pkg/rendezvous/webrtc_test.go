package rendezvous

import (
	"bytes"
	"fmt"
	"testing"
)

const sdpA = "v=0\r\na=group:BUNDLE 0\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=fingerprint:SHA-256 ab:cd:01\r\n"
const sdpB = "v=0\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\na=fingerprint:sha-256 EF:02:03\r\n"

// The binding covers both fingerprints, in offer/answer order, so a swapped
// fingerprint (someone in the signaling path) changes it.
func TestFingerprintBinding(t *testing.T) {
	if got := sdpFingerprint(sdpA); got != "sha-256 AB:CD:01" {
		t.Fatalf("fingerprint %q", got)
	}
	ab, err := fingerprintBinding(sdpA, sdpB)
	if err != nil {
		t.Fatal(err)
	}
	ab2, _ := fingerprintBinding(sdpA, sdpB)
	ba, _ := fingerprintBinding(sdpB, sdpA)
	mitm, _ := fingerprintBinding(sdpA, "a=fingerprint:sha-256 00:00:00\r\n")
	if !bytes.Equal(ab, ab2) || bytes.Equal(ab, ba) || bytes.Equal(ab, mitm) {
		t.Fatal("binding does not depend on both fingerprints in order")
	}
	if _, err := fingerprintBinding(sdpA, "v=0\r\n"); err == nil {
		t.Fatal("SDP without fingerprint accepted")
	}
}

func TestOffersAnsweredAtOnceAreBounded(t *testing.T) {
	w := NewWebRTC(nil)
	for range maxAnswersPer {
		if !w.admit("spammer") {
			t.Fatal("dropped an offer under the limit")
		}
	}
	if w.admit("spammer") {
		t.Fatal("one device went over its limit")
	}
	for i := range maxAnswers - maxAnswersPer {
		if !w.admit(fmt.Sprint("dev", i)) {
			t.Fatalf("dropped offer %d under the limit", i)
		}
	}
	if w.admit("one more") {
		t.Fatal("went over the limit")
	}
	w.answered("spammer")
	if !w.admit("one more") {
		t.Fatal("a finished answer didn't free its place")
	}
}
