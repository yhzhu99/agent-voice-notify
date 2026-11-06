package edge_tts

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	winEpoch      = 11644473600
	edgeCopyright = "Copyright (C) Microsoft Corporation. All rights reserved."
)

var (
	clockSkewSeconds float64
	skewMutex        sync.Mutex
)

type swapMultipliers struct {
	swappedWord    uint32
	swappedSum     uint32
	swappedProduct uint32
}

var (
	swapFirstWord  = swapMultipliers{0xEF0569FB, 0x76F50F34, 0xC3EFEA97}
	swapSecondWord = swapMultipliers{0xC31713DB, 0x1881CE3C, 0x35BD1EC9}
	mixFirstWord   = [4]uint32{0xCF98B111, 0x87085B9F, 0x12CEB96D, 0x257E1D83}
	mixSecondWord  = [4]uint32{0xA27416F5, 0xD38396FF, 0x7C932B89, 0xBFA49F69}
)

func AdjustClockSkew(skewSeconds float64) {
	skewMutex.Lock()
	defer skewMutex.Unlock()
	clockSkewSeconds += skewSeconds
}

func GetUnixTimestamp() float64 {
	return float64(time.Now().UTC().UnixNano())/1e9 + clockSkewSeconds
}

func swapHalves(value uint32) uint32 {
	return (value << 16) | (value >> 16)
}

func swapTerm(word, key uint32, multipliers swapMultipliers) uint32 {
	sum := word*key + swapHalves(word)*multipliers.swappedWord
	product := swapHalves(sum) * multipliers.swappedSum
	return swapHalves(product)*multipliers.swappedProduct + product
}

func swapAndMultiply(value uint32, multipliers [4]uint32) uint32 {
	for _, multiplier := range multipliers {
		value = swapHalves(value) * multiplier
	}
	return value
}

func cs64(message, digest []byte) [8]byte {
	padded := make([]byte, (len(message)+7)/8*8)
	copy(padded, message)
	firstKey := binary.LittleEndian.Uint32(digest[0:4]) | 1
	secondKey := binary.LittleEndian.Uint32(digest[4:8]) | 1

	var swapSum, lastSwap, mix, mixSum uint32
	for offset := 0; offset < len(padded); offset += 8 {
		firstWord := binary.LittleEndian.Uint32(padded[offset : offset+4])
		secondWord := binary.LittleEndian.Uint32(padded[offset+4 : offset+8])
		firstSwap := swapTerm(firstWord, firstKey, swapFirstWord)
		lastSwap = swapTerm(secondWord, secondKey, swapSecondWord)
		swapSum += firstSwap + lastSwap
		mix = swapAndMultiply((mix+firstWord)*firstKey, mixFirstWord)
		mixSum += mix
		mix = swapAndMultiply((mix+secondWord)*secondKey, mixSecondWord)
		mixSum += mix
	}
	var checksum [8]byte
	binary.LittleEndian.PutUint32(checksum[0:4], lastSwap^mix)
	binary.LittleEndian.PutUint32(checksum[4:8], swapSum^mixSum)
	return checksum
}

// HashSecMsGecV2 returns "<cs64>-<sha256>" for a ticks+token input. Exposed
// for tests; GenerateSecMSGec passes the current 5-minute window and token.
func HashSecMsGecV2(input string) string {
	message := []byte(edgeCopyright + input)
	digest := sha256.Sum256(message)
	checksum := cs64(message, digest[:])
	return strings.ToUpper(hex.EncodeToString(checksum[:])) + "-" + strings.ToUpper(hex.EncodeToString(digest[:]))
}

func GenerateSecMSGec() string {
	ticks := int64(GetUnixTimestamp()) + winEpoch
	ticks -= ticks % 300
	windowsTicks := ticks * 10000000
	return HashSecMsGecV2(fmt.Sprintf("%d%s", windowsTicks, TRUSTED_CLIENT_TOKEN))
}
