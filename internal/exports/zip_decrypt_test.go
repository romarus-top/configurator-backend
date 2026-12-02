package exports

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/binary"
	"errors"
)

func decryptFirstZIPForTest(raw []byte, password string) ([]byte, error) {
	if len(raw) < 30 || binary.LittleEndian.Uint32(raw[:4]) != 0x04034b50 {
		return nil, errors.New("нет локального заголовка")
	}
	nameLen := int(binary.LittleEndian.Uint16(raw[26:28]))
	extraLen := int(binary.LittleEndian.Uint16(raw[28:30]))
	plainSize := int(binary.LittleEndian.Uint32(raw[22:26]))
	start := 30 + nameLen + extraLen
	if start+28+plainSize > len(raw) {
		return nil, errors.New("файл обрезан")
	}
	salt := raw[start : start+16]
	derived, err := pbkdf2.Key(sha1.New, password, salt, 1000, 66)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(derived[64:66], raw[start+16:start+18]) {
		return nil, errors.New("пароль не совпал")
	}
	ciphertext := raw[start+18 : start+18+plainSize]
	mac := hmac.New(sha1.New, derived[32:64])
	_, _ = mac.Write(ciphertext)
	if !hmac.Equal(mac.Sum(nil)[:10], raw[start+18+plainSize:start+28+plainSize]) {
		return nil, errors.New("HMAC не совпал")
	}
	block, err := aes.NewCipher(derived[:32])
	if err != nil {
		return nil, err
	}
	plain := append([]byte(nil), ciphertext...)
	decryptWinzipCTRForTest(block, plain)
	return plain, nil
}

func decryptWinzipCTRForTest(block cipher.Block, data []byte) {
	counter := make([]byte, 16)
	counter[0] = 1
	var stream [16]byte
	for len(data) > 0 {
		block.Encrypt(stream[:], counter)
		n := min(len(data), len(stream))
		for i := 0; i < n; i++ {
			data[i] ^= stream[i]
		}
		data = data[n:]
		for i := 0; i < 8; i++ {
			counter[i]++
			if counter[i] != 0 {
				break
			}
		}
	}
}
