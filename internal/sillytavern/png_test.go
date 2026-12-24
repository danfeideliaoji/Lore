package sillytavern

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"strings"
	"testing"
)

type pngChunk struct {
	chunkType  string
	data       []byte
	corruptCRC bool
	customCRC  *uint32
}

func buildChunk(chunkType string, data []byte) pngChunk {
	return pngChunk{chunkType: chunkType, data: data}
}

func buildTextChunk(keyword, text string) pngChunk {
	var buf bytes.Buffer
	buf.WriteString(keyword)
	buf.WriteByte(0)
	buf.WriteString(text)
	return buildChunk("tEXt", buf.Bytes())
}

func buildZTextChunk(keyword, text string) pngChunk {
	var buf bytes.Buffer
	buf.WriteString(keyword)
	buf.WriteByte(0)
	buf.WriteByte(0) // compression method 0 = deflate
	zw := zlib.NewWriter(&buf)
	_, _ = zw.Write([]byte(text))
	_ = zw.Close()
	return buildChunk("zTXt", buf.Bytes())
}

func buildITextChunk(keyword, text string, compressed bool) pngChunk {
	var buf bytes.Buffer
	buf.WriteString(keyword)
	buf.WriteByte(0)
	if compressed {
		buf.WriteByte(1) // compressed flag = 1
		buf.WriteByte(0) // compression method = 0 (deflate)
		buf.WriteByte(0) // null language tag
		buf.WriteByte(0) // null translated keyword
		zw := zlib.NewWriter(&buf)
		_, _ = zw.Write([]byte(text))
		_ = zw.Close()
	} else {
		buf.WriteByte(0) // uncompressed flag = 0
		buf.WriteByte(0) // compression method = 0
		buf.WriteByte(0) // null language tag
		buf.WriteByte(0) // null translated keyword
		buf.WriteString(text)
	}
	return buildChunk("iTXt", buf.Bytes())
}

func buildIHDRChunk(width, height uint32) pngChunk {
	data := make([]byte, 13)
	binary.BigEndian.PutUint32(data[0:4], width)
	binary.BigEndian.PutUint32(data[4:8], height)
	data[8] = 8 // bit depth
	data[9] = 6 // color type RGBA
	data[10] = 0
	data[11] = 0
	data[12] = 0
	return buildChunk("IHDR", data)
}

func build1x1IDATChunk() pngChunk {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	// 1 scanline for 1x1 RGBA: 1 byte filter type (0) + 4 bytes RGBA (0, 0, 0, 0)
	_, _ = zw.Write([]byte{0, 0, 0, 0, 0})
	_ = zw.Close()
	return buildChunk("IDAT", buf.Bytes())
}

func buildIENDChunk() pngChunk {
	return buildChunk("IEND", nil)
}

func encodePNG(chunks ...pngChunk) []byte {
	var buf bytes.Buffer
	// 8-byte PNG signature
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	for _, c := range chunks {
		length := uint32(len(c.data))
		_ = binary.Write(&buf, binary.BigEndian, length)
		typeBytes := []byte(c.chunkType)
		buf.Write(typeBytes)
		buf.Write(c.data)

		var crc uint32
		if c.customCRC != nil {
			crc = *c.customCRC
		} else {
			crc = crc32.ChecksumIEEE(append(typeBytes, c.data...))
			if c.corruptCRC {
				crc ^= 0xffffffff
			}
		}
		_ = binary.Write(&buf, binary.BigEndian, crc)
	}
	return buf.Bytes()
}

const sampleV2JSON = `{
  "spec": "chara_card_v2",
  "spec_version": "2.0",
  "data": {
    "name": "Aria",
    "description": "A melodic bard wandering the valleys.",
    "personality": "Cheerful and musical.",
    "scenario": "By the tavern fireplace.",
    "first_mes": "Let me play you a song of ancient days.",
    "mes_example": "<START>\n{{user}}: What song is that?\n{{char}}: An ancient lullaby.",
    "creator_notes": "Sample V2 card.",
    "system_prompt": "You are Aria the bard.",
    "post_history_instructions": "Speak in lyrical tones.",
    "tags": ["bard", "musician"],
    "alternate_greetings": ["Greetings traveler!"],
    "creator": "BardGuild",
    "character_version": "1.0",
    "extensions": {"melody": "dorian"}
  }
}`

const sampleV3JSON = `{
  "spec": "chara_card_v3",
  "spec_version": "3.0",
  "data": {
    "name": "Lyra",
    "description": "A star-weaver from celestial towers.",
    "personality": "Serene and mysterious.",
    "scenario": "High above the clouds.",
    "first_mes": "The constellations speak of your arrival.",
    "mes_example": "<START>\n{{user}}: Tell me my future.\n{{char}}: The stars never lie.",
    "creator_notes": "Sample V3 card.",
    "system_prompt": "You are Lyra the celestial weaver.",
    "post_history_instructions": "Speak with starry elegance.",
    "tags": ["celestial", "mage"],
    "alternate_greetings": ["Welcome to the starry realm."],
    "creator": "AstralOrder",
    "character_version": "3.0",
    "extensions": {"constellation": "cygnus"}
  }
}`

func TestParsePNG_ValidV2Chara_Base64(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("chara", b64),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.SourceFormat != "png" {
		t.Errorf("expected SourceFormat 'png', got %q", result.SourceFormat)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got %d: %+v", len(result.Warnings), result.Warnings)
	}
	if result.Character.Name != "Aria" {
		t.Errorf("expected Character.Name 'Aria', got %q", result.Character.Name)
	}
	if result.Character.Description != "A melodic bard wandering the valleys." {
		t.Errorf("expected Character.Description 'A melodic bard wandering the valleys.', got %q", result.Character.Description)
	}
	if !bytes.Equal(result.RawCard, bytes.TrimSpace([]byte(sampleV2JSON))) {
		t.Errorf("expected RawCard to match original selected JSON")
	}
}

func TestParsePNG_ValidV3CCV3_Base64(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV3JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("ccv3", b64),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.SourceFormat != "png" {
		t.Errorf("expected SourceFormat 'png', got %q", result.SourceFormat)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got %d: %+v", len(result.Warnings), result.Warnings)
	}
	if result.Character.Name != "Lyra" {
		t.Errorf("expected Character.Name 'Lyra', got %q", result.Character.Name)
	}
	if result.Character.Spec != "chara_card_v3" {
		t.Errorf("expected Spec 'chara_card_v3', got %q", result.Character.Spec)
	}
}

func TestParsePNG_DirectJSON(t *testing.T) {
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("chara", sampleV2JSON),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("direct.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Character.Name != "Aria" {
		t.Errorf("expected Character.Name 'Aria', got %q", result.Character.Name)
	}
}

func TestParsePNG_BothIdentical(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV3JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("ccv3", b64),
		buildTextChunk("chara", b64),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Character.Name != "Lyra" {
		t.Errorf("expected Character.Name 'Lyra', got %q", result.Character.Name)
	}
	// Identical payload must not trigger ccv3_conflict
	for _, w := range result.Warnings {
		if w.Code == "ccv3_conflict" {
			t.Errorf("unexpected ccv3_conflict warning for identical payload")
		}
	}
}

func TestParsePNG_BothConflict(t *testing.T) {
	b64CCV3 := base64.StdEncoding.EncodeToString([]byte(sampleV3JSON))
	b64Chara := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("ccv3", b64CCV3),
		buildTextChunk("chara", b64Chara),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// ccv3 must take precedence
	if result.Character.Name != "Lyra" {
		t.Errorf("expected ccv3 to take precedence with Name 'Lyra', got %q", result.Character.Name)
	}

	foundConflict := false
	for _, w := range result.Warnings {
		if w.Code == "ccv3_conflict" {
			foundConflict = true
			break
		}
	}
	if !foundConflict {
		t.Errorf("expected ccv3_conflict warning when ccv3 and chara differ")
	}
}

func TestParsePNG_BothCharaCorrupted(t *testing.T) {
	b64CCV3 := base64.StdEncoding.EncodeToString([]byte(sampleV3JSON))
	corruptChara := "invalid-chara-payload-not-base64-or-json@@@"
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("ccv3", b64CCV3),
		buildTextChunk("chara", corruptChara),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("expected ccv3 to succeed even if chara is corrupt, got error: %v", err)
	}

	if result.Character.Name != "Lyra" {
		t.Errorf("expected Character.Name 'Lyra', got %q", result.Character.Name)
	}

	foundConflict := false
	for _, w := range result.Warnings {
		if w.Code == "ccv3_conflict" {
			foundConflict = true
			break
		}
	}
	if !foundConflict {
		t.Errorf("expected ccv3_conflict warning when chara is corrupt")
	}
}

func TestParsePNG_CorruptZTXtChara_WithValidCCV3(t *testing.T) {
	b64CCV3 := base64.StdEncoding.EncodeToString([]byte(sampleV3JSON))

	// Construct corrupt zTXt chunk for chara
	var corruptZData bytes.Buffer
	corruptZData.WriteString("chara")
	corruptZData.WriteByte(0)
	corruptZData.WriteByte(0) // compression method = 0
	corruptZData.WriteString("invalid-non-zlib-compressed-garbage-data")
	corruptZChunk := buildChunk("zTXt", corruptZData.Bytes())

	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("ccv3", b64CCV3),
		corruptZChunk,
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("expected ccv3 to succeed when chara zTXt is corrupt, got error: %v", err)
	}

	if result.Character.Name != "Lyra" {
		t.Errorf("expected Character.Name 'Lyra', got %q", result.Character.Name)
	}

	foundConflict := false
	for _, w := range result.Warnings {
		if w.Code == "ccv3_conflict" {
			foundConflict = true
			break
		}
	}
	if !foundConflict {
		t.Errorf("expected ccv3_conflict warning when chara zTXt is corrupt")
	}
}

func TestParsePNG_CorruptZTXtChara_Alone_MustFail(t *testing.T) {
	var corruptZData bytes.Buffer
	corruptZData.WriteString("chara")
	corruptZData.WriteByte(0)
	corruptZData.WriteByte(0) // compression method = 0
	corruptZData.WriteString("invalid-non-zlib-compressed-garbage-data")
	corruptZChunk := buildChunk("zTXt", corruptZData.Bytes())

	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		corruptZChunk,
		buildIENDChunk(),
	)

	_, err := ParseCharacterCard("card.png", pngBytes)
	if err == nil {
		t.Fatalf("expected error when lone chara zTXt is corrupt, got nil")
	}
	if !errors.Is(err, ErrCorruptMetadata) {
		t.Errorf("expected ErrCorruptMetadata, got: %v", err)
	}
}

func TestParsePNG_BothCCV3Corrupted_MustFail(t *testing.T) {
	corruptCCV3 := "invalid-ccv3-payload-not-base64-or-json@@@"
	b64Chara := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("ccv3", corruptCCV3),
		buildTextChunk("chara", b64Chara),
		buildIENDChunk(),
	)

	// Must fail with error! Must NOT silently fall back to chara.
	_, err := ParseCharacterCard("card.png", pngBytes)
	if err == nil {
		t.Fatalf("expected error when ccv3 is corrupt, got nil")
	}
	if !errors.Is(err, ErrCorruptMetadata) {
		t.Errorf("expected ErrCorruptMetadata, got: %v", err)
	}
}

func TestParsePNG_ZTXt_Compressed(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildZTextChunk("chara", b64),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Character.Name != "Aria" {
		t.Errorf("expected Character.Name 'Aria', got %q", result.Character.Name)
	}
}

func TestParsePNG_ITXt_Compressed(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV3JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildITextChunk("ccv3", b64, true),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Character.Name != "Lyra" {
		t.Errorf("expected Character.Name 'Lyra', got %q", result.Character.Name)
	}
}

func TestParsePNG_ITXt_Uncompressed(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildITextChunk("chara", b64, false),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Character.Name != "Aria" {
		t.Errorf("expected Character.Name 'Aria', got %q", result.Character.Name)
	}
}

func TestParsePNG_LargeMetadata(t *testing.T) {
	notes := strings.Repeat("x", 5*1024*1024)
	payload := `{"name":"Large card","creator_notes":"` + notes + `","character_book":{"entries":[{"keys":["city"],"content":"City lore","enabled":true}]}}`
	encoded := base64.StdEncoding.EncodeToString([]byte(payload))
	for _, tc := range []struct {
		name  string
		chunk pngChunk
	}{
		{"text_json", buildTextChunk("chara", payload)},
		{"text_base64", buildTextChunk("chara", encoded)},
		{"itext_json", buildITextChunk("chara", payload, false)},
		{"itext_compressed", buildITextChunk("chara", encoded, true)},
		{"ztext", buildZTextChunk("chara", encoded)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := encodePNG(buildIHDRChunk(1, 1), tc.chunk, build1x1IDATChunk(), buildIENDChunk())
			result, err := ParseCharacterCard("large.png", data)
			if err != nil {
				t.Fatal(err)
			}
			if result.Character.CreatorNotes != notes {
				t.Fatal("large metadata was truncated")
			}
			if result.WorldBook == nil || len(result.WorldBook.Entries) != 1 || result.WorldBook.Entries[0].Content != "City lore" {
				t.Fatal("embedded world book was not preserved")
			}
		})
	}
}

func TestParsePNG_BadSignature(t *testing.T) {
	data := []byte("\x89PNG\r\n\x00\x00corrupt-png-signature-test")
	_, err := ParseCharacterCard("bad_sig.png", data)
	if !errors.Is(err, ErrInvalidPNGSignature) {
		t.Errorf("expected ErrInvalidPNGSignature, got: %v", err)
	}
}

func TestParsePNG_TruncatedChunk(t *testing.T) {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	// Chunk claims length is 1000 bytes, but ends after 4 bytes
	_ = binary.Write(&buf, binary.BigEndian, uint32(1000))
	buf.WriteString("tEXt")
	buf.WriteString("short")

	_, err := ParseCharacterCard("trunc.png", buf.Bytes())
	if !errors.Is(err, ErrTruncatedChunk) {
		t.Errorf("expected ErrTruncatedChunk, got: %v", err)
	}
}

func TestParsePNG_InvalidCRC(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	textChunk := buildTextChunk("chara", b64)
	textChunk.corruptCRC = true

	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		textChunk,
		buildIENDChunk(),
	)

	_, err := ParseCharacterCard("bad_crc.png", pngBytes)
	if !errors.Is(err, ErrInvalidChunkCRC) {
		t.Errorf("expected ErrInvalidChunkCRC, got: %v", err)
	}
}

func TestParsePNG_MissingIEND(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	// Valid chunks, but missing IEND chunk
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("chara", b64),
	)

	_, err := ParseCharacterCard("no_iend.png", pngBytes)
	if !errors.Is(err, ErrMissingIEND) {
		t.Errorf("expected ErrMissingIEND, got: %v", err)
	}
}

func TestParsePNG_NonEmptyIEND(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	badIEND := buildChunk("IEND", []byte{1, 2, 3, 4})

	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("chara", b64),
		badIEND,
	)

	_, err := ParseCharacterCard("bad_iend.png", pngBytes)
	if err == nil {
		t.Fatalf("expected error for non-empty IEND, got nil")
	}
	if !errors.Is(err, ErrCorruptMetadata) {
		t.Errorf("expected ErrCorruptMetadata for non-empty IEND, got: %v", err)
	}
}

func TestParsePNG_TrailingBytesAfterIEND(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("chara", b64),
		buildIENDChunk(),
	)
	// Append trailing bytes after valid IEND
	pngWithTrailing := append(pngBytes, []byte("trailing extra bytes after IEND")...)

	_, err := ParseCharacterCard("trailing.png", pngWithTrailing)
	if err == nil {
		t.Fatalf("expected error for trailing bytes after IEND, got nil")
	}
	if !errors.Is(err, ErrCorruptMetadata) {
		t.Errorf("expected ErrCorruptMetadata for trailing bytes after IEND, got: %v", err)
	}
}

func TestParsePNG_NoCardMetadata(t *testing.T) {
	// Valid PNG with IHDR, IDAT, and IEND, but no chara/ccv3 chunk
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("Author", "SomeArtist"),
		buildIENDChunk(),
	)

	_, err := ParseCharacterCard("no_card.png", pngBytes)
	if !errors.Is(err, ErrNoCardMetadata) {
		t.Errorf("expected ErrNoCardMetadata, got: %v", err)
	}
}

func TestParsePNG_CorruptMetadata_CharaOnly(t *testing.T) {
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		buildTextChunk("chara", "not-base64-and-not-json@@@"),
		buildIENDChunk(),
	)

	_, err := ParseCharacterCard("bad_meta.png", pngBytes)
	if !errors.Is(err, ErrCorruptMetadata) {
		t.Errorf("expected ErrCorruptMetadata, got: %v", err)
	}
}

func TestParsePNG_SizeExceeded(t *testing.T) {
	oversized := make([]byte, MaxCardPNGBytes+10)
	copy(oversized, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})

	_, err := ParseCharacterCard("huge.png", oversized)
	if !errors.Is(err, ErrCardTooLarge) {
		t.Errorf("expected ErrCardTooLarge for oversized PNG, got: %v", err)
	}
}

func TestParsePNG_LargeInvalidCompressedMetadata(t *testing.T) {
	// Large decoded data must still be rejected when it is not valid card metadata.
	var compressedBuf bytes.Buffer
	zw := zlib.NewWriter(&compressedBuf)
	largeData := make([]byte, MaxDecompressedMetadataBytes+1024)
	_, _ = zw.Write(largeData)
	_ = zw.Close()

	var chunkData bytes.Buffer
	chunkData.WriteString("chara")
	chunkData.WriteByte(0)
	chunkData.WriteByte(0) // compression method = 0
	chunkData.Write(compressedBuf.Bytes())

	zChunk := buildChunk("zTXt", chunkData.Bytes())
	pngBytes := encodePNG(
		buildIHDRChunk(100, 100),
		build1x1IDATChunk(),
		zChunk,
		buildIENDChunk(),
	)

	_, err := ParseCharacterCard("bomb.png", pngBytes)
	if !errors.Is(err, ErrCorruptMetadata) {
		t.Errorf("expected corrupt metadata for non-JSON payload, got: %v", err)
	}
}

func TestParsePNG_RealImageDecodeVerification(t *testing.T) {
	// Verify that the generated valid PNG has standard IHDR, IDAT, and IEND
	b64 := base64.StdEncoding.EncodeToString([]byte(sampleV2JSON))
	pngBytes := encodePNG(
		buildIHDRChunk(1, 1),
		build1x1IDATChunk(),
		buildTextChunk("chara", b64),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("real_image.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error parsing valid PNG: %v", err)
	}
	if result.Character.Name != "Aria" {
		t.Errorf("expected Name 'Aria', got %q", result.Character.Name)
	}
}

func TestParsePNG_BothConflict_LargeIntegers(t *testing.T) {
	cardJSON1 := `{"spec":"chara_card_v2","spec_version":"2.0","name":"Alice","extensions":{"seq":9007199254740992}}`
	cardJSON2 := `{"spec":"chara_card_v2","spec_version":"2.0","name":"Alice","extensions":{"seq":9007199254740993}}`

	pngBytes := encodePNG(
		buildIHDRChunk(1, 1),
		buildTextChunk("ccv3", cardJSON1),
		buildTextChunk("chara", cardJSON2),
		build1x1IDATChunk(),
		buildIENDChunk(),
	)

	result, err := ParseCharacterCard("card.png", pngBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasWarning := false
	for _, w := range result.Warnings {
		if w.Code == "ccv3_conflict" {
			hasWarning = true
			break
		}
	}
	if !hasWarning {
		t.Errorf("expected ccv3_conflict warning when ccv3 and chara differ only by large integers beyond float64 precision")
	}
}
