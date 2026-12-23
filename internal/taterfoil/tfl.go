package taterfoil

import (
	"crypto/aes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// Public catalog recipient from PhooeyFoil. This is used only to write
// the shop index. ROMs are never opened by the catalog encoder.
//
//go:embed catalog-public.pem
var publicPEM []byte

var encoder = sync.OnceValues(func() (*zstd.Encoder, error) {
	return zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithSingleSegment(true))
})

func Encode(data []byte) ([]byte, error) {
	block, _ := pem.Decode(publicPEM)
	if block == nil {
		return nil, errors.New("missing catalog public key")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	pub, ok := key.(*rsa.PublicKey)
	if !ok || pub.Size() != 256 {
		return nil, errors.New("invalid catalog public key")
	}
	return encode(data, pub)
}

// Match PhooeyFoil's sh.tfl wire format (encrypt.py --zstd). The 0xfd
// header, wrapped session key, little-endian compressed length, and padded
// AES blocks are required by the client. This format does not replace TLS.
func encode(data []byte, pub *rsa.PublicKey) ([]byte, error) {
	compressor, err := encoder()
	if err != nil {
		return nil, err
	}
	payload := compressor.EncodeAll(data, nil)
	var session [aes.BlockSize]byte
	rand.Read(session[:])
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, session[:], nil)
	if err != nil {
		return nil, err
	}
	cipher, err := aes.NewCipher(session[:])
	if err != nil {
		return nil, err
	}
	header := append([]byte("TINFOIL\xfd"), wrapped...)
	header = binary.LittleEndian.AppendUint64(header, uint64(len(payload)))
	payload = append(payload, make([]byte, aes.BlockSize-len(payload)%aes.BlockSize)...)
	for i := 0; i < len(payload); i += aes.BlockSize {
		cipher.Encrypt(payload[i:], payload[i:])
	}
	return append(header, payload...), nil
}
