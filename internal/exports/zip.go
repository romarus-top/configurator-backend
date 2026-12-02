package exports

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
)

type zipEntry struct {
	File     string `json:"file"`
	Salt     string `json:"salt"`
	Key      string `json:"key"`
	Mac      string `json:"mac"`
	Verifier string `json:"verifier"`
	Session  string `json:"session"`
	Size     uint64 `json:"size"`
	Name     string `json:"name"`
}

type zipKey = zipEntry

type zipFile struct {
	name   string
	size   uint64
	key    zipKey
	reader func() (io.ReadCloser, error)
}

func newZIPKeys(password string, count int) ([]zipKey, error) {
	keys := make([]zipKey, count)
	for i := range keys {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
		derived, err := pbkdf2.Key(sha1.New, password, salt, 1000, 66)
		if err != nil {
			return nil, err
		}
		keys[i] = zipKey{
			Salt: hex.EncodeToString(salt), Key: hex.EncodeToString(derived[:32]),
			Mac: hex.EncodeToString(derived[32:64]), Verifier: hex.EncodeToString(derived[64:66]),
		}
	}
	return keys, nil
}

// zip32Max — предел 32-битных полей ZIP; в тесте уменьшается, чтобы не шифровать 4 ГиБ.
var zip32Max = uint64(^uint32(0))

type zipLayout struct {
	files64         []bool
	end64           bool
	directoryOffset int64
	directorySize   int64
}

func makeZIPLayout(files []zipFile) zipLayout {
	layout := zipLayout{files64: make([]bool, len(files))}
	var offset int64
	for i, file := range files {
		zip64 := file.size+28 > zip32Max || uint64(offset) > zip32Max
		layout.files64[i] = zip64
		localExtra := int64(11)
		centralExtra := int64(11)
		if zip64 {
			localExtra += 20
			centralExtra += 28
		}
		offset += 30 + int64(len([]byte(file.name))) + localExtra + int64(file.size) + 28
		layout.directorySize += 46 + int64(len([]byte(file.name))) + centralExtra
	}
	layout.directoryOffset = offset
	layout.end64 = len(files) > int(^uint16(0)) || uint64(layout.directoryOffset) > zip32Max ||
		uint64(layout.directorySize) > zip32Max
	for _, zip64 := range layout.files64 {
		layout.end64 = layout.end64 || zip64
	}
	return layout
}

func zipSize(files []zipFile) int64 {
	layout := makeZIPLayout(files)
	total := layout.directoryOffset + layout.directorySize + 22
	if layout.end64 {
		total += 76
	}
	return total
}

type zipCentral struct {
	name   string
	size   uint64
	offset uint64
	zip64  bool
}

var zipAESExtra = []byte{0x01, 0x99, 0x07, 0x00, 0x02, 0x00, 'A', 'E', 0x03, 0x00, 0x00}

func writeZIP(writer io.Writer, files []zipFile) error {
	layout := makeZIPLayout(files)
	central := make([]zipCentral, 0, len(files))
	var offset uint64
	for i, file := range files {
		zip64 := layout.files64[i]
		name := []byte(file.name)
		extra := append([]byte(nil), zipAESExtra...)
		if zip64 {
			extra = append(zip64Extra(file.size, file.size+28, 0, false), extra...)
		}
		header := make([]byte, 30)
		binary.LittleEndian.PutUint32(header[0:4], 0x04034b50)
		binary.LittleEndian.PutUint16(header[4:6], 51)
		binary.LittleEndian.PutUint16(header[6:8], 0x0801)
		binary.LittleEndian.PutUint16(header[8:10], 99)
		binary.LittleEndian.PutUint16(header[12:14], 33)
		binary.LittleEndian.PutUint32(header[14:18], 0)
		putZIP32(header[18:22], file.size+28, zip64)
		putZIP32(header[22:26], file.size, zip64)
		binary.LittleEndian.PutUint16(header[26:28], uint16(len(name)))
		binary.LittleEndian.PutUint16(header[28:30], uint16(len(extra)))
		if err := writeZIPBytes(writer, header, name, extra); err != nil {
			return err
		}
		central = append(central, zipCentral{name: file.name, size: file.size, offset: offset, zip64: zip64})
		offset += uint64(len(header)+len(name)+len(extra)) + file.size + 28
		salt, err := hex.DecodeString(file.key.Salt)
		if err != nil {
			return err
		}
		verifier, err := hex.DecodeString(file.key.Verifier)
		if err != nil {
			return err
		}
		if err := writeZIPBytes(writer, salt, verifier); err != nil {
			return err
		}
		reader, err := file.reader()
		if err != nil {
			return err
		}
		mac, err := encryptZIPFile(writer, reader, file.key, file.size)
		closeErr := reader.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err := writeZIPBytes(writer, mac); err != nil {
			return err
		}
	}
	directory := offset
	for _, file := range central {
		name := []byte(file.name)
		extra := append([]byte(nil), zipAESExtra...)
		if file.zip64 {
			extra = append(zip64Extra(file.size, file.size+28, file.offset, true), extra...)
		}
		header := make([]byte, 46)
		binary.LittleEndian.PutUint32(header[0:4], 0x02014b50)
		binary.LittleEndian.PutUint16(header[4:6], 51)
		binary.LittleEndian.PutUint16(header[6:8], 51)
		binary.LittleEndian.PutUint16(header[8:10], 0x0801)
		binary.LittleEndian.PutUint16(header[10:12], 99)
		binary.LittleEndian.PutUint16(header[14:16], 33)
		binary.LittleEndian.PutUint32(header[16:20], 0)
		putZIP32(header[20:24], file.size+28, file.zip64)
		putZIP32(header[24:28], file.size, file.zip64)
		binary.LittleEndian.PutUint16(header[28:30], uint16(len(name)))
		binary.LittleEndian.PutUint16(header[30:32], uint16(len(extra)))
		putZIP32(header[42:46], file.offset, file.zip64)
		if err := writeZIPBytes(writer, header, name, extra); err != nil {
			return err
		}
		offset += uint64(len(header) + len(name) + len(extra))
	}
	if layout.end64 {
		if err := writeZIP64End(writer, directory, offset-directory, uint64(len(central))); err != nil {
			return err
		}
	}
	end := make([]byte, 22)
	binary.LittleEndian.PutUint32(end[0:4], 0x06054b50)
	putZIP16(end[8:10], uint64(len(central)), layout.end64)
	putZIP16(end[10:12], uint64(len(central)), layout.end64)
	putZIP32(end[12:16], offset-directory, layout.end64)
	putZIP32(end[16:20], directory, layout.end64)
	return writeZIPBytes(writer, end)
}

func putZIP16(target []byte, value uint64, max bool) {
	if max {
		value = uint64(^uint16(0))
	}
	binary.LittleEndian.PutUint16(target, uint16(value))
}

func putZIP32(target []byte, value uint64, max bool) {
	if max {
		value = uint64(^uint32(0))
	}
	binary.LittleEndian.PutUint32(target, uint32(value))
}

func zip64Extra(uncompressed, compressed, offset uint64, withOffset bool) []byte {
	size := 16
	if withOffset {
		size = 24
	}
	extra := make([]byte, 4+size)
	binary.LittleEndian.PutUint16(extra[0:2], 0x0001)
	binary.LittleEndian.PutUint16(extra[2:4], uint16(size))
	binary.LittleEndian.PutUint64(extra[4:12], uncompressed)
	binary.LittleEndian.PutUint64(extra[12:20], compressed)
	if withOffset {
		binary.LittleEndian.PutUint64(extra[20:28], offset)
	}
	return extra
}

func writeZIP64End(writer io.Writer, directory, directorySize, count uint64) error {
	offset := directory + directorySize
	record := make([]byte, 56)
	binary.LittleEndian.PutUint32(record[0:4], 0x06064b50)
	binary.LittleEndian.PutUint64(record[4:12], 44)
	binary.LittleEndian.PutUint16(record[12:14], 45)
	binary.LittleEndian.PutUint16(record[14:16], 45)
	binary.LittleEndian.PutUint64(record[24:32], count)
	binary.LittleEndian.PutUint64(record[32:40], count)
	binary.LittleEndian.PutUint64(record[40:48], directorySize)
	binary.LittleEndian.PutUint64(record[48:56], directory)
	locator := make([]byte, 20)
	binary.LittleEndian.PutUint32(locator[0:4], 0x07064b50)
	binary.LittleEndian.PutUint64(locator[8:16], offset)
	binary.LittleEndian.PutUint32(locator[16:20], 1)
	return writeZIPBytes(writer, record, locator)
}

func writeZIPBytes(writer io.Writer, values ...[]byte) error {
	for _, value := range values {
		if _, err := writer.Write(value); err != nil {
			return err
		}
	}
	return nil
}

func encryptZIPFile(writer io.Writer, reader io.Reader, key zipKey, size uint64) ([]byte, error) {
	aesKey, err := hex.DecodeString(key.Key)
	if err != nil {
		return nil, err
	}
	macKey, err := hex.DecodeString(key.Mac)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha1.New, macKey)
	ctr := newWinzipCTR(block)
	buffer := make([]byte, 32*1024)
	var total uint64
	for {
		n, readErr := reader.Read(buffer)
		if n > 0 {
			if total+uint64(n) > size {
				return nil, fmt.Errorf("exports: чтение файла ZIP превысило %d байт", size)
			}
			total += uint64(n)
			ciphertext := append([]byte(nil), buffer[:n]...)
			ctr.xor(ciphertext)
			if err := writeZIPBytes(writer, ciphertext); err != nil {
				return nil, err
			}
			_, _ = mac.Write(ciphertext)
		}
		if readErr == io.EOF {
			if total != size {
				return nil, fmt.Errorf("exports: прочитано %d байт вместо %d", total, size)
			}
			return mac.Sum(nil)[:10], nil
		}
		if readErr != nil {
			return nil, readErr
		}
	}
}

type winzipCTR struct {
	block   cipher.Block
	counter [16]byte
	stream  [16]byte
	used    int
}

func newWinzipCTR(block cipher.Block) *winzipCTR {
	ctr := &winzipCTR{block: block, used: 16}
	ctr.counter[0] = 1
	return ctr
}

func (c *winzipCTR) xor(data []byte) {
	for len(data) > 0 {
		if c.used == 16 {
			c.block.Encrypt(c.stream[:], c.counter[:])
			c.used = 0
			for i := 0; i < 8; i++ {
				c.counter[i]++
				if c.counter[i] != 0 {
					break
				}
			}
		}
		n := min(len(data), 16-c.used)
		for i := 0; i < n; i++ {
			data[i] ^= c.stream[c.used+i]
		}
		c.used += n
		data = data[n:]
	}
}
