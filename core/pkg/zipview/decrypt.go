package zipview

import (
	"archive/zip"
	"bufio"
	"compress/flate"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

// Password protected entries: the original ZIP encryption (ZipCrypto, weak,
// but what most programs still use) and WinZip's AES. The names and sizes in
// such an archive are readable without the password.

// ErrPassword is returned for a missing or wrong password.
var ErrPassword = errors.New("wrong password for the ZIP file")

const (
	methodAES     = 99
	aesExtra      = 0x9901
	aesIterations = 1000 // fixed by the format
	aesMAC        = 10
	aesCheck      = 2
	cryptoHeader  = 12 // ZipCrypto's
)

// aesInfo is what the extra field of an AES entry says.
type aesInfo struct {
	keyLen int    // 16, 24 or 32; the salt is half as long
	method uint16 // how the data is compressed
}

func (a aesInfo) saltLen() int { return a.keyLen / 2 }

func readAES(f *zip.File) (aesInfo, bool) {
	for b := f.Extra; len(b) >= 4; {
		id, n := binary.LittleEndian.Uint16(b), int(binary.LittleEndian.Uint16(b[2:]))
		if b = b[4:]; n > len(b) {
			break
		}
		if id == aesExtra && n >= 7 && b[4] >= 1 && b[4] <= 3 {
			return aesInfo{keyLen: 8 + 8*int(b[4]), method: binary.LittleEndian.Uint16(b[5:])}, true
		}
		b = b[n:]
	}
	return aesInfo{}, false
}

// method is how the entry's data is compressed, whatever protects it.
func method(f *zip.File) uint16 {
	if a, ok := readAES(f); ok && f.Method == methodAES {
		return a.method
	}
	return f.Method
}

// lockedHeader is how many bytes of the data CheckPassword needs.
func lockedHeader(f *zip.File) int64 {
	if a, ok := readAES(f); ok && f.Method == methodAES {
		return int64(a.saltLen() + aesCheck)
	}
	return cryptoHeader
}

// unlock returns the entry's compressed data; raw reads its stored data,
// size bytes from the start. verify also authenticates an AES entry, which
// reads all of it.
func unlock(f *zip.File, raw io.ReaderAt, size int64, password string, verify bool) (io.Reader, error) {
	if size < lockedHeader(f) {
		return nil, ErrDamaged
	}
	if f.Method == methodAES {
		return unlockAES(f, raw, size, password, verify)
	}
	head := make([]byte, cryptoHeader)
	if _, err := io.ReadFull(io.NewSectionReader(raw, 0, cryptoHeader), head); err != nil {
		return nil, err
	}
	k := newZipCrypto(password)
	k.decrypt(head)
	// The last byte repeats one of the checksum or, from programs that
	// don't know that yet, of the time.
	if c := head[cryptoHeader-1]; c != byte(f.CRC32>>24) && c != byte(f.ModifiedTime>>8) {
		return nil, ErrPassword
	}
	return &zipCryptoReader{r: io.NewSectionReader(raw, cryptoHeader, size-cryptoHeader), k: k}, nil
}

func unlockAES(f *zip.File, raw io.ReaderAt, size int64, password string, verify bool) (io.Reader, error) {
	a, ok := readAES(f)
	start := int64(a.saltLen() + aesCheck)
	n := size - start - aesMAC
	if !ok || n < 0 {
		return nil, ErrDamaged
	}
	head := make([]byte, start)
	if _, err := io.ReadFull(io.NewSectionReader(raw, 0, start), head); err != nil {
		return nil, err
	}
	keys, err := pbkdf2.Key(sha1.New, password, head[:a.saltLen()], aesIterations, 2*a.keyLen+aesCheck)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(keys[2*a.keyLen:], head[a.saltLen():]) {
		return nil, ErrPassword
	}
	if verify { // before anything of it is used
		mac := hmac.New(sha1.New, keys[a.keyLen:2*a.keyLen])
		if _, err := io.Copy(mac, io.NewSectionReader(raw, start, n)); err != nil {
			return nil, err
		}
		want := make([]byte, aesMAC)
		if _, err := io.ReadFull(io.NewSectionReader(raw, start+n, aesMAC), want); err != nil {
			return nil, err
		}
		if !hmac.Equal(mac.Sum(nil)[:aesMAC], want) {
			return nil, fmt.Errorf("%w: it was changed, or the password is wrong", ErrDamaged)
		}
	}
	block, err := aes.NewCipher(keys[:a.keyLen])
	if err != nil {
		return nil, err
	}
	return &aesReader{r: io.NewSectionReader(raw, start, n), block: block}, nil
}

// aesReader decrypts AES in the format's own counter mode: the counter is
// little-endian and starts at 1, where crypto/cipher's is big-endian.
type aesReader struct {
	r     io.Reader
	block cipher.Block
	n     uint64
	pad   [aes.BlockSize]byte
	left  int
}

func (a *aesReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	for i := range p[:n] {
		if a.left == 0 {
			a.n++
			var ctr [aes.BlockSize]byte
			binary.LittleEndian.PutUint64(ctr[:], a.n)
			a.block.Encrypt(a.pad[:], ctr[:])
			a.left = aes.BlockSize
		}
		p[i] ^= a.pad[aes.BlockSize-a.left]
		a.left--
	}
	return n, err
}

type zipCrypto [3]uint32

func newZipCrypto(password string) *zipCrypto {
	k := &zipCrypto{0x12345678, 0x23456789, 0x34567890}
	for i := range len(password) {
		k.update(password[i])
	}
	return k
}

func crcByte(crc uint32, b byte) uint32 { return crc32.IEEETable[byte(crc)^b] ^ crc>>8 }

func (k *zipCrypto) update(b byte) {
	k[0] = crcByte(k[0], b)
	k[1] = (k[1]+k[0]&0xff)*134775813 + 1
	k[2] = crcByte(k[2], byte(k[1]>>24))
}

func (k *zipCrypto) decrypt(p []byte) {
	for i, c := range p {
		t := k[2] | 2
		p[i] = c ^ byte(t*(t^1)>>8)
		k.update(p[i])
	}
}

type zipCryptoReader struct {
	r io.Reader
	k *zipCrypto
}

func (z *zipCryptoReader) Read(p []byte) (int, error) {
	n, err := z.r.Read(p)
	z.k.decrypt(p[:n])
	return n, err
}

// unpackLocked writes a protected entry's content to w, stopping past its
// stated size, and checks it.
func (a *Archive) unpackLocked(f *zip.File, password string, w io.Writer) (int64, error) {
	off, err := f.DataOffset()
	if err != nil {
		return 0, err
	}
	size := int64(f.CompressedSize64)
	r, err := unlock(f, io.NewSectionReader(a.src, off, size), size, password, true)
	if err != nil {
		return 0, err
	}
	r = bufio.NewReaderSize(r, 64<<10)
	if method(f) == zip.Deflate {
		rc := flate.NewReader(r)
		defer rc.Close()
		r = rc
	}
	sum := crc32.NewIEEE()
	n, err := io.Copy(io.MultiWriter(w, sum), io.LimitReader(r, int64(f.UncompressedSize64)))
	if err != nil {
		return n, err
	}
	if extra, _ := r.Read(make([]byte, 1)); extra > 0 {
		return n, fmt.Errorf("%w: larger than it says", ErrDamaged)
	}
	// Newer AES entries leave the checksum out: they are authenticated.
	if (f.Method != methodAES || f.CRC32 != 0) && sum.Sum32() != f.CRC32 {
		return n, zip.ErrChecksum // or a wrong password that passed the one-byte check
	}
	return n, nil
}
