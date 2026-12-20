package binary

import (
	"fmt"
	"math"
	"strconv"

	"go.mau.fi/whatsmeow/binary/token"
	"go.mau.fi/whatsmeow/types"
)

type binaryEncoder struct {
	data []byte
}

func newEncoder() *binaryEncoder {
	return &binaryEncoder{[]byte{0}}
}

func (w *binaryEncoder) getData() []byte {
	return w.data
}

func (w *binaryEncoder) pushByte(b byte) {
	w.data = append(w.data, b)
}

func (w *binaryEncoder) pushBytes(bytes []byte) {
	w.data = append(w.data, bytes...)
}

func (w *binaryEncoder) pushIntN(value, n int, littleEndian bool) {
	for i := range n {
		var curShift int
		if littleEndian {
			curShift = i
		} else {
			curShift = n - i - 1
		}
		w.pushByte(byte((value >> uint(curShift*8)) & 0xFF))
	}
}

func (w *binaryEncoder) pushInt20(value int) {
	w.pushBytes([]byte{byte((value >> 16) & 0x0F), byte((value >> 8) & 0xFF), byte(value & 0xFF)})
}

func (w *binaryEncoder) pushInt8(value int) {
	w.pushIntN(value, 1, false)
}

func (w *binaryEncoder) pushInt16(value int) {
	w.pushIntN(value, 2, false)
}

func (w *binaryEncoder) pushInt32(value int) {
	w.pushIntN(value, 4, false)
}

func (w *binaryEncoder) pushString(value string) {
	w.pushBytes([]byte(value))
}

func (w *binaryEncoder) writeByteLength(length int) error {
	if length < 0 {
		return fmt.Errorf("length is negative: %d", length)
	} else if length < 256 {
		w.pushByte(token.Binary8)
		w.pushInt8(length)
	} else if length < (1 << 20) {
		w.pushByte(token.Binary20)
		w.pushInt20(length)
	} else if length < math.MaxInt32 {
		w.pushByte(token.Binary32)
		w.pushInt32(length)
	} else {
		return fmt.Errorf("length is too large: %d", length)
	}
	return nil
}

const tagSize = 1

func (w *binaryEncoder) writeNode(n Node) error {
	if n.Tag == "0" {
		w.pushByte(token.List8)
		w.pushByte(token.ListEmpty)
		return nil
	}

	hasContent := 0
	if n.Content != nil {
		hasContent = 1
	}

	if err := w.writeListStart(2*w.countAttributes(n.Attrs) + tagSize + hasContent); err != nil {
		return err
	}
	if err := w.writeString(n.Tag); err != nil {
		return err
	}
	if err := w.writeAttributes(n.Attrs); err != nil {
		return err
	}
	if n.Content != nil {
		return w.write(n.Content)
	}
	return nil
}

func (w *binaryEncoder) write(data any) error {
	switch typedData := data.(type) {
	case nil:
		w.pushByte(token.ListEmpty)
		return nil
	case types.JID:
		return w.writeJID(typedData)
	case string:
		return w.writeString(typedData)
	case int:
		return w.writeString(strconv.Itoa(typedData))
	case int32:
		return w.writeString(strconv.FormatInt(int64(typedData), 10))
	case uint:
		return w.writeString(strconv.FormatUint(uint64(typedData), 10))
	case uint32:
		return w.writeString(strconv.FormatUint(uint64(typedData), 10))
	case int64:
		return w.writeString(strconv.FormatInt(typedData, 10))
	case uint64:
		return w.writeString(strconv.FormatUint(typedData, 10))
	case bool:
		return w.writeString(strconv.FormatBool(typedData))
	case []byte:
		return w.writeBytes(typedData)
	case []Node:
		if err := w.writeListStart(len(typedData)); err != nil {
			return err
		}
		for _, n := range typedData {
			if err := w.writeNode(n); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("%w: %T", ErrInvalidType, typedData)
	}
}

func (w *binaryEncoder) writeString(data string) error {
	var dictIndex byte
	if tokenIndex, ok := token.IndexOfSingleToken(data); ok {
		w.pushByte(tokenIndex)
		return nil
	} else if dictIndex, tokenIndex, ok = token.IndexOfDoubleByteToken(data); ok {
		w.pushByte(token.Dictionary0 + dictIndex)
		w.pushByte(tokenIndex)
		return nil
	} else if validateNibble(data) {
		return w.writePackedBytes(data, token.Nibble8)
	} else if validateHex(data) {
		return w.writePackedBytes(data, token.Hex8)
	} else {
		return w.writeStringRaw(data)
	}
}

func (w *binaryEncoder) writeBytes(value []byte) error {
	if err := w.writeByteLength(len(value)); err != nil {
		return err
	}
	w.pushBytes(value)
	return nil
}

func (w *binaryEncoder) writeStringRaw(value string) error {
	if err := w.writeByteLength(len(value)); err != nil {
		return err
	}
	w.pushString(value)
	return nil
}

func (w *binaryEncoder) writeJID(jid types.JID) error {
	if ((jid.Server == types.DefaultUserServer || jid.Server == types.HiddenUserServer) && jid.Device > 0) ||
		jid.Server == types.HostedServer || jid.Server == types.HostedLIDServer {
		if jid.Device > math.MaxUint8 {
			return fmt.Errorf("AD JID device is too large: %d", jid.Device)
		}
		w.pushByte(token.ADJID)
		w.pushByte(jid.ActualAgent())
		w.pushByte(uint8(jid.Device))
		return w.writeString(jid.User)
	} else if jid.Server == types.MessengerServer {
		w.pushByte(token.FBJID)
		if err := w.write(jid.User); err != nil {
			return err
		}
		w.pushInt16(int(jid.Device))
		return w.write(jid.Server)
	} else if jid.Server == types.InteropServer {
		w.pushByte(token.InteropJID)
		if err := w.write(jid.User); err != nil {
			return err
		}
		w.pushInt16(int(jid.Device))
		w.pushInt16(int(jid.Integrator))
		return w.write(jid.Server)
	} else {
		w.pushByte(token.JIDPair)
		if len(jid.User) == 0 {
			w.pushByte(token.ListEmpty)
		} else if err := w.write(jid.User); err != nil {
			return err
		}
		return w.write(jid.Server)
	}
}

func (w *binaryEncoder) writeAttributes(attributes Attrs) error {
	for key, val := range attributes {
		if val == "" || val == nil {
			continue
		}

		if err := w.writeString(key); err != nil {
			return err
		}
		if err := w.write(val); err != nil {
			return err
		}
	}
	return nil
}

func (w *binaryEncoder) countAttributes(attributes Attrs) (count int) {
	for _, val := range attributes {
		if val == "" || val == nil {
			continue
		}
		count += 1
	}
	return
}

func (w *binaryEncoder) writeListStart(listSize int) error {
	if listSize < 0 {
		return fmt.Errorf("list size is negative: %d", listSize)
	} else if listSize == 0 {
		w.pushByte(byte(token.ListEmpty))
	} else if listSize < 256 {
		w.pushByte(byte(token.List8))
		w.pushInt8(listSize)
	} else if listSize <= math.MaxUint16 {
		w.pushByte(byte(token.List16))
		w.pushInt16(listSize)
	} else {
		return fmt.Errorf("list size is too large: %d", listSize)
	}
	return nil
}

func (w *binaryEncoder) writePackedBytes(value string, dataType int) error {
	if len(value) > token.PackedMax {
		return fmt.Errorf("too many bytes to pack: %d", len(value))
	}

	var packer func(byte) byte
	if dataType == token.Nibble8 {
		packer = packNibble
	} else if dataType == token.Hex8 {
		packer = packHex
	} else {
		return fmt.Errorf("invalid packed byte data type %v", dataType)
	}

	w.pushByte(byte(dataType))

	roundedLength := byte(math.Ceil(float64(len(value)) / 2.0))
	if len(value)%2 != 0 {
		roundedLength |= 128
	}
	w.pushByte(roundedLength)
	for i, l := 0, len(value)/2; i < l; i++ {
		w.pushByte(w.packBytePair(packer, value[2*i], value[2*i+1]))
	}
	if len(value)%2 != 0 {
		w.pushByte(w.packBytePair(packer, value[len(value)-1], '\x00'))
	}
	return nil
}

func (w *binaryEncoder) packBytePair(packer func(byte) byte, part1, part2 byte) byte {
	return (packer(part1) << 4) | packer(part2)
}

func validateNibble(value string) bool {
	if len(value) > token.PackedMax {
		return false
	}
	for _, char := range value {
		if !(char >= '0' && char <= '9') && char != '-' && char != '.' {
			return false
		}
	}
	return true
}

func packNibble(value byte) byte {
	switch value {
	case '-':
		return 10
	case '.':
		return 11
	case 0:
		return 15
	default:
		if value >= '0' && value <= '9' {
			return value - '0'
		}
		// This should be validated beforehand
		panic(fmt.Errorf("invalid string to pack as nibble: %d / '%s'", value, string(value)))
	}
}

func validateHex(value string) bool {
	if len(value) > token.PackedMax {
		return false
	}
	for _, char := range value {
		if !(char >= '0' && char <= '9') && !(char >= 'A' && char <= 'F') {
			return false
		}
	}
	return true
}

func packHex(value byte) byte {
	switch {
	case value >= '0' && value <= '9':
		return value - '0'
	case value >= 'A' && value <= 'F':
		return 10 + value - 'A'
	case value == 0:
		return 15
	default:
		// This should be validated beforehand
		panic(fmt.Errorf("invalid string to pack as hex: %d / '%s'", value, string(value)))
	}
}
