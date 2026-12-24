package sillytavern

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
)

type metadataEntry struct {
	text string
	err  error
}

// parsePNGCharacterCard extracts character card metadata from a PNG file.
// It parses the PNG container structure (signature, chunks, CRC32, IEND chunk)
// and looks for text chunks (tEXt, zTXt, iTXt) with keywords "ccv3" or "chara".
//
// Decision rule for ccv3 vs chara:
//   - If ccv3 is present: it is parsed first. If corrupted, an error is returned (no fallback to chara).
//     If chara is also present, it is checked: if chara is corrupted or has conflicting content,
//     a stable "ccv3_conflict" warning is recorded. The ccv3 payload is used.
//   - If only chara is present: it is parsed. If corrupted, an error is returned.
//   - If neither is present: ErrNoCardMetadata is returned.
//
// NOTE: This parser only validates PNG container structure and text chunk metadata.
// It does NOT decode IDAT pixel data or claim that image pixels are decodable.
func parsePNGCharacterCard(data []byte) (ParseResult, error) {
	if len(data) > MaxCardPNGBytes {
		return ParseResult{}, fmt.Errorf("%w: PNG size %d exceeds %d bytes", ErrCardTooLarge, len(data), MaxCardPNGBytes)
	}

	if len(data) < 8 || !bytes.Equal(data[:8], pngSignature) {
		return ParseResult{}, ErrInvalidPNGSignature
	}

	offset := 8
	var hasIEND bool
	metadata := make(map[string]metadataEntry)

	for offset < len(data) {
		// Need at least 8 bytes for length (4) + type (4)
		if offset+8 > len(data) {
			return ParseResult{}, ErrTruncatedChunk
		}

		length := binary.BigEndian.Uint32(data[offset : offset+4])
		chunkType := string(data[offset+4 : offset+8])

		// Bound check: chunk length cannot exceed file size limit
		if length > uint32(MaxCardPNGBytes) {
			return ParseResult{}, ErrCardTooLarge
		}

		// Check chunk boundary: length(4) + type(4) + data(length) + crc(4) = 12 + length
		chunkTotal := uint64(offset) + 12 + uint64(length)
		if chunkTotal > uint64(len(data)) {
			return ParseResult{}, ErrTruncatedChunk
		}

		chunkData := data[offset+8 : offset+8+int(length)]
		crcOffset := offset + 8 + int(length)
		expectedCRC := binary.BigEndian.Uint32(data[crcOffset : crcOffset+4])

		// Calculate CRC over chunk type + chunk data
		actualCRC := crc32.ChecksumIEEE(data[offset+4 : crcOffset])
		if actualCRC != expectedCRC {
			return ParseResult{}, ErrInvalidChunkCRC
		}

		if chunkType == "IEND" {
			if length != 0 {
				return ParseResult{}, fmt.Errorf("%w: IEND chunk must have length 0, got %d", ErrCorruptMetadata, length)
			}
			if chunkTotal != uint64(len(data)) {
				return ParseResult{}, fmt.Errorf("%w: trailing bytes found after IEND chunk", ErrCorruptMetadata)
			}
			hasIEND = true
			offset = int(chunkTotal)
			break
		}

		switch chunkType {
		case "tEXt":
			kw, text, err := parseTextChunk(chunkData)
			if isCardKeyword(kw) {
				metadata[kw] = metadataEntry{text: text, err: err}
			}
		case "zTXt":
			kw, text, err := parseZTextChunk(chunkData)
			if isCardKeyword(kw) {
				metadata[kw] = metadataEntry{text: text, err: err}
			}
		case "iTXt":
			kw, text, err := parseITextChunk(chunkData)
			if isCardKeyword(kw) {
				metadata[kw] = metadataEntry{text: text, err: err}
			}
		}

		offset = int(chunkTotal)
	}

	if !hasIEND {
		return ParseResult{}, ErrMissingIEND
	}

	return resolvePNGMetadata(metadata)
}

func isCardKeyword(kw string) bool {
	return kw == "ccv3" || kw == "chara"
}

func parseTextChunk(chunkData []byte) (string, string, error) {
	idx := bytes.IndexByte(chunkData, 0)
	if idx <= 0 || idx > 79 {
		return "", "", nil
	}
	keyword := string(chunkData[:idx])
	if !isCardKeyword(keyword) {
		return keyword, "", nil
	}
	textBytes := chunkData[idx+1:]
	return keyword, string(textBytes), nil
}

func parseZTextChunk(chunkData []byte) (string, string, error) {
	idx := bytes.IndexByte(chunkData, 0)
	if idx <= 0 || idx > 79 {
		return "", "", nil
	}
	keyword := string(chunkData[:idx])
	if !isCardKeyword(keyword) {
		return keyword, "", nil
	}

	if len(chunkData) < idx+2 {
		return keyword, "", fmt.Errorf("%w: truncated zTXt header", ErrCorruptMetadata)
	}
	compMethod := chunkData[idx+1]
	if compMethod != 0 {
		return keyword, "", fmt.Errorf("%w: unsupported zTXt compression method %d", ErrCorruptMetadata, compMethod)
	}

	compressed := chunkData[idx+2:]
	text, err := decompressZlib(compressed)
	if err != nil {
		return keyword, "", err
	}
	return keyword, text, nil
}

func parseITextChunk(chunkData []byte) (string, string, error) {
	idx := bytes.IndexByte(chunkData, 0)
	if idx <= 0 || idx > 79 {
		return "", "", nil
	}
	keyword := string(chunkData[:idx])
	if !isCardKeyword(keyword) {
		return keyword, "", nil
	}

	rest := chunkData[idx+1:]
	if len(rest) < 2 {
		return keyword, "", fmt.Errorf("%w: truncated iTXt header", ErrCorruptMetadata)
	}
	compFlag := rest[0]
	compMethod := rest[1]
	rest = rest[2:]

	idxLang := bytes.IndexByte(rest, 0)
	if idxLang < 0 {
		return keyword, "", fmt.Errorf("%w: missing iTXt language tag terminator", ErrCorruptMetadata)
	}
	rest = rest[idxLang+1:]

	idxTrans := bytes.IndexByte(rest, 0)
	if idxTrans < 0 {
		return keyword, "", fmt.Errorf("%w: missing iTXt translated keyword terminator", ErrCorruptMetadata)
	}
	textBytes := rest[idxTrans+1:]

	var text string
	if compFlag == 1 {
		if compMethod != 0 {
			return keyword, "", fmt.Errorf("%w: unsupported iTXt compression method %d", ErrCorruptMetadata, compMethod)
		}
		decompressed, err := decompressZlib(textBytes)
		if err != nil {
			return keyword, "", err
		}
		text = decompressed
	} else {
		text = string(textBytes)
	}
	return keyword, text, nil
}

func decompressZlib(compressed []byte) (string, error) {
	zReader, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return "", fmt.Errorf("%w: zlib reader init: %v", ErrCorruptMetadata, err)
	}
	defer zReader.Close()

	decompressed, err := io.ReadAll(zReader)
	if err != nil {
		return "", fmt.Errorf("%w: zlib decompress: %v", ErrCorruptMetadata, err)
	}
	return string(decompressed), nil
}

func resolvePNGMetadata(metadata map[string]metadataEntry) (ParseResult, error) {
	entryCCV3, hasCCV3 := metadata["ccv3"]
	entryChara, hasChara := metadata["chara"]

	if !hasCCV3 && !hasChara {
		return ParseResult{}, ErrNoCardMetadata
	}

	var selectedPayload []byte
	var pngWarnings []Warning

	if hasCCV3 {
		if entryCCV3.err != nil {
			if errors.Is(entryCCV3.err, ErrMetadataTooLarge) {
				return ParseResult{}, entryCCV3.err
			}
			return ParseResult{}, fmt.Errorf("%w: ccv3 chunk invalid: %v", ErrCorruptMetadata, entryCCV3.err)
		}
		rawCCV3, errCCV3 := decodeTavernTextPayload(entryCCV3.text)
		if errCCV3 != nil {
			if errors.Is(errCCV3, ErrMetadataTooLarge) {
				return ParseResult{}, errCCV3
			}
			return ParseResult{}, fmt.Errorf("%w: ccv3 metadata corrupt: %v", ErrCorruptMetadata, errCCV3)
		}
		selectedPayload = rawCCV3

		if hasChara {
			if entryChara.err != nil {
				pngWarnings = append(pngWarnings, Warning{
					Code:    "ccv3_conflict",
					Path:    "metadata",
					Message: fmt.Sprintf("ccv3 and chara metadata both present; chara chunk is corrupt: %v", entryChara.err),
				})
			} else {
				rawChara, errChara := decodeTavernTextPayload(entryChara.text)
				if errChara != nil || !jsonEqual(rawCCV3, rawChara) {
					pngWarnings = append(pngWarnings, Warning{
						Code:    "ccv3_conflict",
						Path:    "metadata",
						Message: "ccv3 and chara metadata differ or chara is corrupt; using ccv3",
					})
				}
			}
		}
	} else {
		// Only chara exists
		if entryChara.err != nil {
			if errors.Is(entryChara.err, ErrMetadataTooLarge) {
				return ParseResult{}, entryChara.err
			}
			return ParseResult{}, fmt.Errorf("%w: chara chunk invalid: %v", ErrCorruptMetadata, entryChara.err)
		}
		rawChara, errChara := decodeTavernTextPayload(entryChara.text)
		if errChara != nil {
			if errors.Is(errChara, ErrMetadataTooLarge) {
				return ParseResult{}, errChara
			}
			return ParseResult{}, fmt.Errorf("%w: chara metadata corrupt: %v", ErrCorruptMetadata, errChara)
		}
		selectedPayload = rawChara
	}

	return parseCharacterCardJSON(selectedPayload, "png", pngWarnings)
}

func decodeTavernTextPayload(text string) ([]byte, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, errors.New("empty metadata string")
	}

	// 1. Direct JSON check
	if strings.HasPrefix(trimmed, "{") {
		var test map[string]json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &test); err == nil && test != nil {
			return []byte(trimmed), nil
		}
	}

	// 2. Base64 decode
	cleanBase64 := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, trimmed)

	raw, err := base64.StdEncoding.DecodeString(cleanBase64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(cleanBase64)
		if err != nil {
			return nil, fmt.Errorf("base64 decode: %w", err)
		}
	}

	rawTrimmed := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(rawTrimmed, []byte("{")) {
		return nil, errors.New("decoded metadata is not a JSON object")
	}

	var test map[string]json.RawMessage
	if err := json.Unmarshal(rawTrimmed, &test); err != nil || test == nil {
		return nil, fmt.Errorf("decoded metadata is not valid JSON object: %w", err)
	}

	return rawTrimmed, nil
}
