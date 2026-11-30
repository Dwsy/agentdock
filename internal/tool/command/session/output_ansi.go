package session

import "bytes"

type ansiState uint8

const (
	ansiText ansiState = iota
	ansiEscape
	ansiEscapeIntermediate
	ansiCSI
	ansiOSC
	ansiControlString
)

// Keep parser state per stream because a pipe read can end inside an escape sequence.
func (state *ansiState) writePlain(dst *bytes.Buffer, data []byte) {
	const escape = '\x1b'
	for len(data) > 0 {
		if *state == ansiText {
			index := bytes.IndexByte(data, escape)
			if index < 0 {
				dst.Write(data)
				return
			}
			dst.Write(data[:index])
			data = data[index:]
		}
		b := data[0]
		data = data[1:]
		if b == escape {
			*state = ansiEscape
			continue
		}
		if b == '\x18' || b == '\x1a' { // CAN and SUB cancel an escape sequence.
			*state = ansiText
			continue
		}
		switch *state {
		case ansiEscape:
			switch b {
			case '[':
				*state = ansiCSI
			case ']':
				*state = ansiOSC
			case 'P', 'X', '^', '_':
				*state = ansiControlString
			default:
				if b >= 0x20 && b <= 0x2f {
					*state = ansiEscapeIntermediate
				} else {
					*state = ansiText
					if b < 0x30 || b > 0x7e {
						dst.WriteByte(b)
					}
				}
			}
		case ansiEscapeIntermediate, ansiCSI:
			parameterEnd := byte(0x2f)
			if *state == ansiCSI {
				parameterEnd = 0x3f
			}
			if b < 0x20 || b > parameterEnd {
				*state = ansiText
				if b < 0x20 || b > 0x7e {
					dst.WriteByte(b)
				}
			}
		case ansiOSC:
			if b == '\a' {
				*state = ansiText
			}
		case ansiControlString:
			// ESC starts the string terminator (ESC followed by backslash).
		}
	}
}
