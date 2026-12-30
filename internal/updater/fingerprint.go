package updater

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
)

// Authenticode signer fingerprint extraction: PE certificate
// table → PKCS#7 SignedData → the certificate whose issuer +
// serial match the first SignerInfo. A structural port of the
// minimal DER walker in legacy-electron/src/updater.js — same
// fail-closed posture: any structural surprise yields "" (no
// valid signature), never a guess.

// readCertificateTable reads the PE security directory (data
// directory 4; its "virtual address" field is a file offset for
// this one directory) and returns the first PKCS#7
// (WIN_CERT_TYPE_PKCS_SIGNED_DATA) blob, or nil.
func readCertificateTable(buf []byte) []byte {
	if len(buf) < 0x40+4 {
		return nil
	}
	if buf[0] != 0x4d || buf[1] != 0x5a { // "MZ"
		return nil
	}
	peOffset := int(binary.LittleEndian.Uint32(buf[0x3c:]))
	if peOffset+24 > len(buf) {
		return nil
	}
	if binary.LittleEndian.Uint32(buf[peOffset:]) != 0x4550 { // "PE\0\0"
		return nil
	}
	coff := peOffset + 4
	optionalSize := int(binary.LittleEndian.Uint16(buf[coff+16:]))
	optional := coff + 20
	if optional+optionalSize > len(buf) || optionalSize < 2 {
		return nil
	}
	magic := binary.LittleEndian.Uint16(buf[optional:])
	var dataDirs int
	switch magic {
	case 0x20b: // PE32+
		dataDirs = optional + 112
	case 0x10b: // PE32
		dataDirs = optional + 96
	default:
		return nil
	}
	securityEntry := dataDirs + 4*8
	if securityEntry+8 > optional+optionalSize {
		return nil
	}
	tableOffset := int(binary.LittleEndian.Uint32(buf[securityEntry:]))
	tableSize := int(binary.LittleEndian.Uint32(buf[securityEntry+4:]))
	if tableOffset == 0 || tableSize == 0 || tableOffset+tableSize > len(buf) {
		return nil
	}
	offset := tableOffset
	end := tableOffset + tableSize
	for offset+8 <= end {
		length := int(binary.LittleEndian.Uint32(buf[offset:]))
		typ := binary.LittleEndian.Uint16(buf[offset+6:])
		if length < 8 || offset+length > len(buf) {
			return nil
		}
		if typ == 0x0002 { // WIN_CERT_TYPE_PKCS_SIGNED_DATA
			return buf[offset+8 : offset+length]
		}
		offset += (length + 7) / 8 * 8 // entries are 8-byte aligned
	}
	return nil
}

// --- minimal DER walker (single-byte tags, definite lengths) ---

type tlv struct {
	tag          byte
	headerLength int
	length       int
	contentStart int
	total        int
}

func readTLV(buf []byte, offset int) (tlv, bool) {
	var t tlv
	if offset+2 > len(buf) {
		return t, false
	}
	t.tag = buf[offset]
	if t.tag&0x1f == 0x1f { // multi-byte tags: not in these structures
		return t, false
	}
	p := offset + 1
	lengthByte := buf[p]
	p++
	length := int(lengthByte)
	if lengthByte&0x80 != 0 {
		count := int(lengthByte & 0x7f)
		if count == 0 || count > 4 || p+count > len(buf) {
			return t, false
		}
		length = 0
		for i := 0; i < count; i++ {
			length = length*256 + int(buf[p+i])
		}
		p += count
	}
	if p+length > len(buf) {
		return t, false
	}
	t.headerLength = p - offset
	t.length = length
	t.contentStart = p
	t.total = p - offset + length
	return t, true
}

type tlvChild struct {
	tlv   tlv
	start int
}

func tlvChildren(buf []byte, parent tlv) ([]tlvChild, bool) {
	var children []tlvChild
	offset := parent.contentStart
	end := parent.contentStart + parent.length
	for offset < end {
		child, ok := readTLV(buf, offset)
		if !ok {
			return nil, false
		}
		children = append(children, tlvChild{tlv: child, start: offset})
		offset += child.total
	}
	if offset != end {
		return nil, false
	}
	return children, true
}

func stripLeadingZeros(b []byte) []byte {
	i := 0
	for i < len(b)-1 && b[i] == 0 {
		i++
	}
	return b[i:]
}

// signedDataOID is the DER content bytes of the PKCS#7 SignedData
// OID (1.2.840.113549.1.7.2).
var signedDataOID = []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x02}

type certInfo struct {
	der       []byte
	serial    []byte
	issuerDER []byte
}

// SignerFingerprint256FromPKCS7 extracts the signer certificate's
// SHA-256 fingerprint from a PKCS#7 SignedData blob: the
// certificate in the bag whose issuer + serial match the first
// SignerInfo. "" on any structural surprise.
func SignerFingerprint256FromPKCS7(pkcs7 []byte) string {
	outer, ok := readTLV(pkcs7, 0)
	if !ok || outer.tag != 0x30 {
		return ""
	}
	contentInfo, ok := tlvChildren(pkcs7, outer)
	if !ok || len(contentInfo) < 2 {
		return ""
	}
	oidTLV := contentInfo[0].tlv
	if !bytes.Equal(pkcs7[oidTLV.contentStart:oidTLV.contentStart+oidTLV.length], signedDataOID) {
		return ""
	}
	explicit := contentInfo[1].tlv
	if explicit.tag != 0xa0 {
		return ""
	}
	signedData, ok := readTLV(pkcs7, explicit.contentStart)
	if !ok || signedData.tag != 0x30 {
		return ""
	}
	parts, ok := tlvChildren(pkcs7, signedData)
	if !ok {
		return ""
	}

	var certBag *tlvChild
	for i := range parts {
		if parts[i].tlv.tag == 0xa0 {
			certBag = &parts[i]
			break
		}
	}
	if certBag == nil {
		return ""
	}
	certElements, ok := tlvChildren(pkcs7, certBag.tlv)
	if !ok {
		return ""
	}
	var certs []certInfo
	for _, el := range certElements {
		if el.tlv.tag != 0x30 {
			continue
		}
		der := pkcs7[el.start : el.start+el.tlv.total]
		fields, ok := tlvChildren(pkcs7, el.tlv)
		if !ok || len(fields) == 0 {
			continue
		}
		tbsFields, ok := tlvChildren(pkcs7, fields[0].tlv)
		if !ok || len(tbsFields) < 4 {
			continue
		}
		idx := 0
		if tbsFields[0].tlv.tag == 0xa0 { // optional [0] version
			idx = 1
		}
		if idx+2 >= len(tbsFields) {
			continue
		}
		serialTLV := tbsFields[idx].tlv
		issuerEl := tbsFields[idx+2]
		certs = append(certs, certInfo{
			der:       der,
			serial:    pkcs7[serialTLV.contentStart : serialTLV.contentStart+serialTLV.length],
			issuerDER: pkcs7[issuerEl.start : issuerEl.start+issuerEl.tlv.total],
		})
	}
	if len(certs) == 0 {
		return ""
	}

	signerInfosEl := parts[len(parts)-1]
	if signerInfosEl.tlv.tag != 0x31 {
		return ""
	}
	signerInfos, ok := tlvChildren(pkcs7, signerInfosEl.tlv)
	if !ok || len(signerInfos) == 0 {
		return ""
	}
	signerInfo, ok := tlvChildren(pkcs7, signerInfos[0].tlv)
	if !ok || len(signerInfo) < 2 {
		return ""
	}
	issuerAndSerial, ok := tlvChildren(pkcs7, signerInfo[1].tlv)
	if !ok || len(issuerAndSerial) < 2 {
		return ""
	}
	refIssuerDER := pkcs7[issuerAndSerial[0].start : issuerAndSerial[0].start+issuerAndSerial[0].tlv.total]
	refSerialTLV := issuerAndSerial[1].tlv
	refSerial := pkcs7[refSerialTLV.contentStart : refSerialTLV.contentStart+refSerialTLV.length]

	for _, cert := range certs {
		if bytes.Equal(stripLeadingZeros(cert.serial), stripLeadingZeros(refSerial)) &&
			bytes.Equal(cert.issuerDER, refIssuerDER) {
			sum := sha256.Sum256(cert.der)
			return FormatFingerprint256(sum[:])
		}
	}
	return ""
}

// SignerFingerprint256FromExe is the signer fingerprint of a
// signed exe's bytes — "" when the file is unsigned or the
// signature doesn't parse.
func SignerFingerprint256FromExe(exeBytes []byte) string {
	pkcs7 := readCertificateTable(exeBytes)
	if pkcs7 == nil {
		return ""
	}
	return SignerFingerprint256FromPKCS7(pkcs7)
}
