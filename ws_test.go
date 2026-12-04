package main

import (
	"bufio"
	"bytes"
	"testing"
)

func TestWSAcceptKey(t *testing.T) {
	got := wsAcceptKey("dGhlIHNhbXBsZSBub25jZQ==")
	want := "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="
	if got != want {
		t.Fatalf("wsAcceptKey = %q, want %q", got, want)
	}
}

func TestEncodeFrameSmall(t *testing.T) {
	got := encodeFrame(opText, []byte("hello"))
	want := []byte{0x81, 0x05, 'h', 'e', 'l', 'l', 'o'}
	if !bytes.Equal(got, want) {
		t.Fatalf("frame = %v, want %v", got, want)
	}
}

func TestEncodeFrameMedium(t *testing.T) {
	payload := bytes.Repeat([]byte("a"), 300)
	got := encodeFrame(opText, payload)
	if got[0] != 0x81 || got[1] != 126 {
		t.Fatalf("header = %v", got[:4])
	}
	if int(got[2])<<8|int(got[3]) != 300 {
		t.Fatalf("length = %d", int(got[2])<<8|int(got[3]))
	}
	if len(got) != 4+300 {
		t.Fatalf("frame len = %d", len(got))
	}
}

func TestEncodeFrameLarge(t *testing.T) {
	payload := bytes.Repeat([]byte("b"), 70000)
	got := encodeFrame(opText, payload)
	if got[0] != 0x81 || got[1] != 127 {
		t.Fatalf("header = %v", got[:4])
	}
	var n uint64
	for i := 2; i < 10; i++ {
		n = n<<8 | uint64(got[i])
	}
	if n != 70000 {
		t.Fatalf("length = %d", n)
	}
}

func maskedFrame(opcode byte, payload []byte) []byte {
	mask := []byte{0x12, 0x34, 0x56, 0x78}
	frame := []byte{0x80 | opcode, 0x80 | byte(len(payload))}
	frame = append(frame, mask...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	return frame
}

func TestReadFrameMasked(t *testing.T) {
	r := bufio.NewReader(bytes.NewReader(maskedFrame(opText, []byte("hello"))))
	op, payload, err := readFrame(r)
	if err != nil {
		t.Fatal(err)
	}
	if op != opText || string(payload) != "hello" {
		t.Fatalf("op=%d payload=%q", op, payload)
	}
}

func TestReadFrameExtendedLength(t *testing.T) {
	payload := bytes.Repeat([]byte("z"), 400)
	frame := []byte{0x80 | opText, 0x80 | 126, 0x01, 0x90}
	mask := []byte{1, 2, 3, 4}
	frame = append(frame, mask...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	op, got, err := readFrame(bufio.NewReader(bytes.NewReader(frame)))
	if err != nil {
		t.Fatal(err)
	}
	if op != opText || !bytes.Equal(got, payload) {
		t.Fatalf("op=%d len=%d", op, len(got))
	}
}

func TestReadFrameClose(t *testing.T) {
	op, _, err := readFrame(bufio.NewReader(bytes.NewReader(maskedFrame(opClose, []byte{0x03, 0xe8}))))
	if err != nil {
		t.Fatal(err)
	}
	if op != opClose {
		t.Fatalf("op = %d", op)
	}
}
