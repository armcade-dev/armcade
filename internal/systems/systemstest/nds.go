package systemstest

import "encoding/binary"

// NDSHeader returns the 0x200-byte header of a Nintendo DS ROM with valid logo and header CRCs.
func NDSHeader(gameCode, title string, unitCode byte) []byte {
	h := make([]byte, 0x200)
	copy(h[0x00:0x0C], title)
	copy(h[0x0C:0x10], gameCode)
	h[0x12] = unitCode
	binary.LittleEndian.PutUint16(h[0x15C:], 0xCF56)
	binary.LittleEndian.PutUint16(h[0x15E:], ndsCRC16(h[:0x15E]))
	return h
}

// ndsCRC16 is CRC-16/MODBUS, the checksum of the DS header.
func ndsCRC16(b []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, c := range b {
		crc ^= uint16(c)
		for range 8 {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}
