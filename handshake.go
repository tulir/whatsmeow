// Copyright (c) 2021 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/cloudflare/circl/kem/mlkem/mlkem512"
	"go.mau.fi/libsignal/ecc"
	"google.golang.org/protobuf/proto"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waCert"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/util/keys"
)

const NoiseHandshakeResponseTimeout = 20 * time.Second
const WACertIssuerSerial = 0

const (
	pqTLVTagKemName            = 0x01
	pqTLVTagKemPublicKey       = 0x02
	pqTLVTagClientIKCiphertext = 0x01
	pqTLVTagClientIKEphemeral  = 0x03
	pqTLVTagServerIKCiphertext = 0x04

	pqServerHelloTLVPrefixLen = 3 + len("MLKEM512") + 3 + mlkem512.PublicKeySize // 814 bytes
	pqIKCiphertextTLVLen      = 3 + mlkem512.CiphertextSize                      // 771 bytes
	pqIKEphemeralPayloadLen   = 2 + mlkem512.PublicKeySize                       // 802 bytes
	pqIKEphemeralTLVLen       = 3 + pqIKEphemeralPayloadLen                      // 805 bytes
)

var (
	pqKemNameMLKEM512    = []byte("MLKEM512")
	pqClientKemEphPrefix = [2]byte{0x11, 0x00}
	ErrHandshakeTimeout  = errors.New("timed out waiting for handshake response")
	WACertPubKey         = [...]byte{0x14, 0x23, 0x75, 0x57, 0x4d, 0xa, 0x58, 0x71, 0x66, 0xaa, 0xe7, 0x1e, 0xbe, 0x51, 0x64, 0x37, 0xc4, 0xa2, 0x8b, 0x73, 0xe3, 0x69, 0x5c, 0x6c, 0xe1, 0xf7, 0xf9, 0x54, 0x5d, 0xa8, 0xee, 0x6b}
)

func (cli *Client) marshalClientPayload() ([]byte, error) {
	var clientPayload *waWa6.ClientPayload
	if cli.GetClientPayload != nil {
		clientPayload = cli.GetClientPayload()
	} else {
		clientPayload = cli.Store.GetClientPayload()
	}
	if clientPayload == nil {
		return nil, fmt.Errorf("got nil client payload")
	}
	payloadBytes, err := proto.Marshal(clientPayload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal client payload: %w", err)
	}
	return payloadBytes, nil
}

func readHandshakeResponse(fs *socket.FrameSocket) (*waWa6.HandshakeMessage, error) {
	var resp []byte
	select {
	case resp = <-fs.Frames:
	case <-fs.Context().Done():
		return nil, fmt.Errorf("%w while waiting for handshake response", socket.ErrSocketClosed)
	case <-time.After(NoiseHandshakeResponseTimeout):
		return nil, ErrHandshakeTimeout
	}
	var handshakeResponse waWa6.HandshakeMessage
	if err := proto.Unmarshal(resp, &handshakeResponse); err != nil {
		return nil, fmt.Errorf("failed to unmarshal handshake response: %w", err)
	}
	return &handshakeResponse, nil
}

func parsePQServerHelloPayload(payload []byte) (mlkemPub []byte, certBytes []byte, err error) {
	if len(payload) <= pqServerHelloTLVPrefixLen {
		return nil, nil, fmt.Errorf("PQ ServerHello payload too short: got %d bytes, need > %d", len(payload), pqServerHelloTLVPrefixLen)
	}
	if payload[0] != pqTLVTagKemName {
		return nil, nil, fmt.Errorf("unexpected PQ ServerHello KEM name TLV tag 0x%02x (expected 0x%02x)", payload[0], pqTLVTagKemName)
	}
	nameLen := int(binary.BigEndian.Uint16(payload[1:3]))
	if nameLen != len(pqKemNameMLKEM512) || !bytes.Equal(payload[3:3+nameLen], pqKemNameMLKEM512) {
		return nil, nil, fmt.Errorf("unexpected PQ ServerHello KEM name %q (expected %q)", payload[3:min(len(payload), 3+nameLen)], pqKemNameMLKEM512)
	}
	pkOffset := 3 + nameLen
	if payload[pkOffset] != pqTLVTagKemPublicKey {
		return nil, nil, fmt.Errorf("unexpected PQ ServerHello public key TLV tag 0x%02x (expected 0x%02x)", payload[pkOffset], pqTLVTagKemPublicKey)
	}
	pkLen := int(binary.BigEndian.Uint16(payload[pkOffset+1 : pkOffset+3]))
	if pkLen != mlkem512.PublicKeySize {
		return nil, nil, fmt.Errorf("unexpected PQ ServerHello ML-KEM-512 public key length %d (expected %d)", pkLen, mlkem512.PublicKeySize)
	}
	pkStart := pkOffset + 3
	pkEnd := pkStart + pkLen
	return payload[pkStart:pkEnd], payload[pkEnd:], nil
}

func encapsulateMLKEM512(rawPubKey []byte) (ct []byte, ss []byte, err error) {
	if len(rawPubKey) != mlkem512.PublicKeySize {
		return nil, nil, fmt.Errorf("invalid ML-KEM-512 public key length %d (expected %d)", len(rawPubKey), mlkem512.PublicKeySize)
	}
	var pk mlkem512.PublicKey
	if err := pk.Unpack(rawPubKey); err != nil {
		return nil, nil, fmt.Errorf("invalid ML-KEM-512 public key: %w", err)
	}
	var seed [mlkem512.EncapsulationSeedSize]byte
	if _, err := rand.Read(seed[:]); err != nil {
		return nil, nil, fmt.Errorf("failed to generate ML-KEM-512 encapsulation randomness: %w", err)
	}
	ct = make([]byte, mlkem512.CiphertextSize)
	ss = make([]byte, mlkem512.SharedKeySize)
	pk.EncapsulateTo(ct, ss, seed[:])
	return ct, ss, nil
}

func encodePQIKClientCiphertextTLV(ct []byte) []byte {
	out := make([]byte, pqIKCiphertextTLVLen)
	out[0] = pqTLVTagClientIKCiphertext
	binary.BigEndian.PutUint16(out[1:3], uint16(mlkem512.CiphertextSize))
	copy(out[3:], ct)
	return out
}

func encodePQIKClientEphemeralTLV(ephPayload []byte) []byte {
	out := make([]byte, pqIKEphemeralTLVLen)
	out[0] = pqTLVTagClientIKEphemeral
	binary.BigEndian.PutUint16(out[1:3], uint16(pqIKEphemeralPayloadLen))
	copy(out[3:], ephPayload)
	return out
}

func decodePQIKServerCiphertextTLV(tlv []byte) ([]byte, error) {
	if len(tlv) != pqIKCiphertextTLVLen {
		return nil, fmt.Errorf("invalid PQ ServerHello extendedCiphertext TLV length %d (expected %d)", len(tlv), pqIKCiphertextTLVLen)
	}
	if tlv[0] != pqTLVTagServerIKCiphertext {
		return nil, fmt.Errorf("unexpected PQ ServerHello extendedCiphertext TLV tag 0x%02x (expected 0x%02x)", tlv[0], pqTLVTagServerIKCiphertext)
	}
	ctLen := int(binary.BigEndian.Uint16(tlv[1:3]))
	if ctLen != mlkem512.CiphertextSize {
		return nil, fmt.Errorf("unexpected PQ ServerHello extendedCiphertext length %d (expected %d)", ctLen, mlkem512.CiphertextSize)
	}
	return tlv[3:], nil
}

// doHandshake implements classical Noise (XX, IK, XXfallback) and post-quantum Noise
// (XXkem-FS, IKkem-FS, XXkem-FSfallback with ML-KEM-512) for the WhatsApp protocol.
func (cli *Client) doHandshake(fs *socket.FrameSocket, ephemeralKP keys.KeyPair) (chan *waBinary.Node, error) {
	cached := cli.GetServerNoiseKeys()
	if cli.NoiseHandshakeMode == NoiseHandshakePQ {
		if cached != nil && len(cached.MLKEM512) == mlkem512.PublicKeySize {
			return cli.doIKKemFSHandshake(fs, ephemeralKP, cached)
		}
		return cli.doXXHandshake(fs, ephemeralKP, true)
	}
	if cached != nil {
		return cli.doIKHandshake(fs, ephemeralKP, cached)
	}
	return cli.doXXHandshake(fs, ephemeralKP, false)
}

func (cli *Client) doXXHandshake(fs *socket.FrameSocket, ephemeralKP keys.KeyPair, pq bool) (chan *waBinary.Node, error) {
	nh := socket.NewNoiseHandshake()
	pattern := socket.NoiseStartPattern
	clientHello := &waWa6.HandshakeMessage_ClientHello{
		Ephemeral: ephemeralKP.Pub[:],
	}
	if pq {
		pattern = socket.NoiseXXKemFSPattern
		clientHello.PqMode = waWa6.HandshakeMessage_XXKEM_FS.Enum()
	}
	nh.Start(pattern, fs.Header)
	nh.Authenticate(ephemeralKP.Pub[:])

	data, err := proto.Marshal(&waWa6.HandshakeMessage{ClientHello: clientHello})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal handshake message: %w", err)
	}
	if err = fs.SendFrame(data); err != nil {
		return nil, fmt.Errorf("failed to send handshake message: %w", err)
	}

	handshakeResponse, err := readHandshakeResponse(fs)
	if err != nil {
		return nil, err
	}
	payloadBytes, err := cli.marshalClientPayload()
	if err != nil {
		return nil, err
	}
	return cli.finishXXServerHello(nh, fs, ephemeralKP, handshakeResponse.GetServerHello(), payloadBytes, pq, cli.EnableNoiseIKResume || pq)
}

func (cli *Client) doIKHandshake(fs *socket.FrameSocket, ephemeralKP keys.KeyPair, cached *ServerNoiseKeys) (chan *waBinary.Node, error) {
	payloadBytes, err := cli.marshalClientPayload()
	if err != nil {
		return nil, err
	}
	// Capture the Noise prologue before SendFrame clears fs.Header.
	header := append([]byte(nil), fs.Header...)

	nh := socket.NewNoiseHandshake()
	nh.Start(socket.NoiseIKPattern, header)
	nh.Authenticate(cached.Static[:])
	nh.Authenticate(ephemeralKP.Pub[:])
	if err = nh.MixSharedSecretIntoKey(*ephemeralKP.Priv, cached.Static); err != nil {
		return nil, fmt.Errorf("failed to mix server static key in IK: %w", err)
	}
	encryptedStatic := nh.Encrypt(cli.Store.NoiseKey.Pub[:])
	if err = nh.MixSharedSecretIntoKey(*cli.Store.NoiseKey.Priv, cached.Static); err != nil {
		return nil, fmt.Errorf("failed to mix static-static secret in IK: %w", err)
	}
	encryptedPayload := nh.Encrypt(payloadBytes)

	data, err := proto.Marshal(&waWa6.HandshakeMessage{
		ClientHello: &waWa6.HandshakeMessage_ClientHello{
			Ephemeral: ephemeralKP.Pub[:],
			Static:    encryptedStatic,
			Payload:   encryptedPayload,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal IK handshake message: %w", err)
	}
	if err = fs.SendFrame(data); err != nil {
		return nil, fmt.Errorf("failed to send IK handshake message: %w", err)
	}

	handshakeResponse, err := readHandshakeResponse(fs)
	if err != nil {
		return nil, err
	}
	serverHello := handshakeResponse.GetServerHello()
	if len(serverHello.GetStatic()) > 0 {
		// Server rejected 0-RTT IK resume (e.g. rotated static key) -> Noise_XXfallback.
		fallback := socket.NewNoiseHandshake()
		fallback.Start(socket.NoiseXXFallbackPattern, header)
		fallback.Authenticate(ephemeralKP.Pub[:])
		return cli.finishXXServerHello(fallback, fs, ephemeralKP, serverHello, payloadBytes, false, true)
	}

	serverEphemeral := serverHello.GetEphemeral()
	serverPayloadCiphertext := serverHello.GetPayload()
	if len(serverEphemeral) != 32 || serverPayloadCiphertext == nil {
		return nil, fmt.Errorf("missing parts of IK handshake response")
	}
	serverEphemeralArr := *(*[32]byte)(serverEphemeral)

	nh.Authenticate(serverEphemeral)
	if err = nh.MixSharedSecretIntoKey(*ephemeralKP.Priv, serverEphemeralArr); err != nil {
		return nil, fmt.Errorf("failed to mix server ephemeral key in IK: %w", err)
	}
	if err = nh.MixSharedSecretIntoKey(*cli.Store.NoiseKey.Priv, serverEphemeralArr); err != nil {
		return nil, fmt.Errorf("failed to mix noise private key in IK: %w", err)
	}
	if _, err = nh.Decrypt(serverPayloadCiphertext); err != nil {
		return nil, fmt.Errorf("failed to decrypt IK server payload: %w", err)
	}

	return cli.finalizeHandshakeSocket(nh, fs)
}

func (cli *Client) doIKKemFSHandshake(fs *socket.FrameSocket, ephemeralKP keys.KeyPair, cached *ServerNoiseKeys) (chan *waBinary.Node, error) {
	payloadBytes, err := cli.marshalClientPayload()
	if err != nil {
		return nil, err
	}
	// Capture the Noise prologue before SendFrame clears fs.Header.
	header := append([]byte(nil), fs.Header...)

	nh := socket.NewNoiseHandshake()
	nh.Start(socket.NoiseIKKemFSPattern, header)
	// Pre-message `<- s`: X25519 static public key ONLY.
	nh.Authenticate(cached.Static[:])
	// -> e
	nh.Authenticate(ephemeralKP.Pub[:])

	// -> ekem: encapsulate to cached server ML-KEM-512 public key
	ct1, ss1, err := encapsulateMLKEM512(cached.MLKEM512)
	if err != nil {
		return nil, fmt.Errorf("failed to encapsulate IKkem-FS static KEM: %w", err)
	}
	nh.Authenticate(ct1)
	if err = nh.MixIntoKey(ss1); err != nil {
		return nil, fmt.Errorf("failed to mix IKkem-FS static KEM shared secret: %w", err)
	}

	// -> ekem_eph: generate ephemeral ML-KEM-512 keypair, mix [0x11, 0x00] || pk_800
	ephKemPub, ephKemPriv, err := mlkem512.GenerateKeyPair(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("failed to generate ephemeral ML-KEM-512 keypair: %w", err)
	}
	ephKemPubBytes, err := ephKemPub.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("failed to marshal ephemeral ML-KEM-512 public key: %w", err)
	}
	ephPayload := make([]byte, pqIKEphemeralPayloadLen)
	copy(ephPayload[0:2], pqClientKemEphPrefix[:])
	copy(ephPayload[2:], ephKemPubBytes)
	nh.Authenticate(ephPayload)

	// -> es
	if err = nh.MixSharedSecretIntoKey(*ephemeralKP.Priv, cached.Static); err != nil {
		return nil, fmt.Errorf("failed to mix server static key in IKkem-FS: %w", err)
	}

	// -> combined s || payload (ClientHello.Static is unset)
	combined := make([]byte, 32+len(payloadBytes))
	copy(combined[:32], cli.Store.NoiseKey.Pub[:])
	copy(combined[32:], payloadBytes)
	encryptedCombined := nh.Encrypt(combined)

	// -> ss
	if err = nh.MixSharedSecretIntoKey(*cli.Store.NoiseKey.Priv, cached.Static); err != nil {
		return nil, fmt.Errorf("failed to mix static-static secret in IKkem-FS: %w", err)
	}

	data, err := proto.Marshal(&waWa6.HandshakeMessage{
		ClientHello: &waWa6.HandshakeMessage_ClientHello{
			Ephemeral:          ephemeralKP.Pub[:],
			Payload:            encryptedCombined,
			ExtendedCiphertext: encodePQIKClientCiphertextTLV(ct1),
			ExtendedEphemeral:  encodePQIKClientEphemeralTLV(ephPayload),
			PqMode:             waWa6.HandshakeMessage_IKKEM_FS.Enum(),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal IKkem-FS handshake message: %w", err)
	}
	if err = fs.SendFrame(data); err != nil {
		return nil, fmt.Errorf("failed to send IKkem-FS handshake message: %w", err)
	}

	handshakeResponse, err := readHandshakeResponse(fs)
	if err != nil {
		return nil, err
	}
	serverHello := handshakeResponse.GetServerHello()
	if len(serverHello.GetStatic()) > 0 {
		// Server rejected 0-RTT IKkem-FS resume (e.g. rotated static/KEM key) -> Noise_XXkem-FSfallback.
		fallback := socket.NewNoiseHandshake()
		fallback.Start(socket.NoiseXXKemFSFallbackPattern, header)
		fallback.Authenticate(ephemeralKP.Pub[:])
		return cli.finishXXServerHello(fallback, fs, ephemeralKP, serverHello, payloadBytes, true, true)
	}

	serverEphemeral := serverHello.GetEphemeral()
	serverPayloadCiphertext := serverHello.GetPayload()
	if len(serverEphemeral) != 32 || serverPayloadCiphertext == nil {
		return nil, fmt.Errorf("missing parts of IKkem-FS handshake response")
	}
	serverEphemeralArr := *(*[32]byte)(serverEphemeral)

	// <- e
	nh.Authenticate(serverEphemeral)

	// <- kem_fs: decapsulate server's TLV 0x04 ciphertext with ephemeral ML-KEM-512 private key
	ct2, err := decodePQIKServerCiphertextTLV(serverHello.GetExtendedCiphertext())
	if err != nil {
		return nil, fmt.Errorf("failed to decode IKkem-FS server ciphertext: %w", err)
	}
	ss2 := make([]byte, mlkem512.SharedKeySize)
	ephKemPriv.DecapsulateTo(ss2, ct2)
	nh.Authenticate(ct2)
	if err = nh.MixIntoKey(ss2); err != nil {
		return nil, fmt.Errorf("failed to mix IKkem-FS forward-secrecy shared secret: %w", err)
	}

	// <- ee, se
	if err = nh.MixSharedSecretIntoKey(*ephemeralKP.Priv, serverEphemeralArr); err != nil {
		return nil, fmt.Errorf("failed to mix server ephemeral key in IKkem-FS: %w", err)
	}
	if err = nh.MixSharedSecretIntoKey(*cli.Store.NoiseKey.Priv, serverEphemeralArr); err != nil {
		return nil, fmt.Errorf("failed to mix noise private key in IKkem-FS: %w", err)
	}
	if _, err = nh.Decrypt(serverPayloadCiphertext); err != nil {
		return nil, fmt.Errorf("failed to decrypt IKkem-FS server payload: %w", err)
	}

	return cli.finalizeHandshakeSocket(nh, fs)
}

func (cli *Client) finishXXServerHello(
	nh *socket.NoiseHandshake,
	fs *socket.FrameSocket,
	ephemeralKP keys.KeyPair,
	serverHello *waWa6.HandshakeMessage_ServerHello,
	clientFinishPayloadBytes []byte,
	pq bool,
	cacheServerKeys bool,
) (chan *waBinary.Node, error) {
	serverEphemeral := serverHello.GetEphemeral()
	serverStaticCiphertext := serverHello.GetStatic()
	certificateCiphertext := serverHello.GetPayload()
	if len(serverEphemeral) != 32 || serverStaticCiphertext == nil || certificateCiphertext == nil {
		return nil, fmt.Errorf("missing parts of handshake response")
	}
	serverEphemeralArr := *(*[32]byte)(serverEphemeral)

	nh.Authenticate(serverEphemeral)
	if err := nh.MixSharedSecretIntoKey(*ephemeralKP.Priv, serverEphemeralArr); err != nil {
		return nil, fmt.Errorf("failed to mix server ephemeral key in: %w", err)
	}

	staticDecrypted, err := nh.Decrypt(serverStaticCiphertext)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt server static ciphertext: %w", err)
	} else if len(staticDecrypted) != 32 {
		return nil, fmt.Errorf("unexpected length of server static plaintext %d (expected 32)", len(staticDecrypted))
	}
	serverStaticArr := *(*[32]byte)(staticDecrypted)
	if err = nh.MixSharedSecretIntoKey(*ephemeralKP.Priv, serverStaticArr); err != nil {
		return nil, fmt.Errorf("failed to mix server static key in: %w", err)
	}

	payloadDecrypted, err := nh.Decrypt(certificateCiphertext)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt noise certificate ciphertext: %w", err)
	}

	certDecrypted := payloadDecrypted
	var serverMLKEM512Pub []byte
	if pq {
		serverMLKEM512Pub, certDecrypted, err = parsePQServerHelloPayload(payloadDecrypted)
		if err != nil {
			return nil, fmt.Errorf("failed to parse PQ server hello payload: %w", err)
		}
	}

	if err = verifyServerCert(certDecrypted, staticDecrypted); err != nil {
		return nil, fmt.Errorf("failed to verify server cert: %w", err)
	}

	var extendedCiphertext []byte
	if pq {
		// KEM step runs immediately after ServerHello.payload and BEFORE ClientFinish.static.
		var ss []byte
		extendedCiphertext, ss, err = encapsulateMLKEM512(serverMLKEM512Pub)
		if err != nil {
			return nil, fmt.Errorf("failed to encapsulate PQ ClientFinish KEM: %w", err)
		}
		nh.Authenticate(extendedCiphertext)
		if err = nh.MixIntoKey(ss); err != nil {
			return nil, fmt.Errorf("failed to mix PQ ClientFinish KEM shared secret: %w", err)
		}
	}

	encryptedPubkey := nh.Encrypt(cli.Store.NoiseKey.Pub[:])
	if err = nh.MixSharedSecretIntoKey(*cli.Store.NoiseKey.Priv, serverEphemeralArr); err != nil {
		return nil, fmt.Errorf("failed to mix noise private key in: %w", err)
	}

	encryptedClientFinishPayload := nh.Encrypt(clientFinishPayloadBytes)
	data, err := proto.Marshal(&waWa6.HandshakeMessage{
		ClientFinish: &waWa6.HandshakeMessage_ClientFinish{
			Static:             encryptedPubkey,
			Payload:            encryptedClientFinishPayload,
			ExtendedCiphertext: extendedCiphertext,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal handshake finish message: %w", err)
	}
	if err = fs.SendFrame(data); err != nil {
		return nil, fmt.Errorf("failed to send handshake finish message: %w", err)
	}

	if cacheServerKeys {
		cli.SetServerNoiseKeys(&ServerNoiseKeys{
			Static:   serverStaticArr,
			MLKEM512: serverMLKEM512Pub,
		})
	}

	return cli.finalizeHandshakeSocket(nh, fs)
}

func (cli *Client) finalizeHandshakeSocket(nh *socket.NoiseHandshake, fs *socket.FrameSocket) (chan *waBinary.Node, error) {
	queue := make(chan *waBinary.Node, handlerQueueSize)
	ns, err := nh.Finish(fs, cli.makeFrameHandler(queue), cli.onDisconnect)
	if err != nil {
		return nil, fmt.Errorf("failed to create noise socket: %w", err)
	}
	cli.socket = ns
	return queue, nil
}

func checkCertValidity(cert *waCert.CertChain_NoiseCertificate_Details) error {
	notBefore := time.Unix(int64(cert.GetNotBefore()), 0)
	notAfter := time.Unix(int64(cert.GetNotAfter()), 0)
	now := time.Now()
	if now.Before(notBefore) {
		return fmt.Errorf("certificate not valid yet (current time %s is before %s)", now, notBefore)
	} else if now.After(notAfter) {
		return fmt.Errorf("certificate expired (current time %s is after %s)", now, notAfter)
	}
	return nil
}

func verifyServerCert(certDecrypted, staticDecrypted []byte) error {
	var certChain waCert.CertChain
	err := proto.Unmarshal(certDecrypted, &certChain)
	if err != nil {
		return fmt.Errorf("failed to unmarshal noise certificate: %w", err)
	}
	var intermediateCertDetails, leafCertDetails waCert.CertChain_NoiseCertificate_Details
	intermediateCertDetailsRaw := certChain.GetIntermediate().GetDetails()
	intermediateCertSignature := certChain.GetIntermediate().GetSignature()
	leafCertDetailsRaw := certChain.GetLeaf().GetDetails()
	leafCertSignature := certChain.GetLeaf().GetSignature()
	if intermediateCertDetailsRaw == nil || intermediateCertSignature == nil || leafCertDetailsRaw == nil || leafCertSignature == nil {
		return fmt.Errorf("missing parts of noise certificate")
	} else if len(intermediateCertSignature) != 64 {
		return fmt.Errorf("unexpected length of intermediate cert signature %d (expected 64)", len(intermediateCertSignature))
	} else if len(leafCertSignature) != 64 {
		return fmt.Errorf("unexpected length of leaf cert signature %d (expected 64)", len(leafCertSignature))
	} else if !ecc.VerifySignature(ecc.NewDjbECPublicKey(WACertPubKey), intermediateCertDetailsRaw, [64]byte(intermediateCertSignature)) {
		return fmt.Errorf("failed to verify intermediate cert signature")
	} else if err = proto.Unmarshal(intermediateCertDetailsRaw, &intermediateCertDetails); err != nil {
		return fmt.Errorf("failed to unmarshal noise certificate details: %w", err)
	} else if intermediateCertDetails.GetIssuerSerial() != WACertIssuerSerial {
		return fmt.Errorf("unexpected intermediate issuer serial %d (expected %d)", intermediateCertDetails.GetIssuerSerial(), WACertIssuerSerial)
	} else if len(intermediateCertDetails.GetKey()) != 32 {
		return fmt.Errorf("unexpected length of intermediate cert key %d (expected 32)", len(intermediateCertDetails.GetKey()))
	} else if !ecc.VerifySignature(ecc.NewDjbECPublicKey([32]byte(intermediateCertDetails.GetKey())), leafCertDetailsRaw, [64]byte(leafCertSignature)) {
		return fmt.Errorf("failed to verify intermediate cert signature")
	} else if err = checkCertValidity(&intermediateCertDetails); err != nil {
		return fmt.Errorf("intermediate cert %w", err)
	} else if err = proto.Unmarshal(leafCertDetailsRaw, &leafCertDetails); err != nil {
		return fmt.Errorf("failed to unmarshal noise certificate details: %w", err)
	} else if leafCertDetails.GetIssuerSerial() != intermediateCertDetails.GetSerial() {
		return fmt.Errorf("unexpected leaf issuer serial %d (expected %d)", leafCertDetails.GetIssuerSerial(), intermediateCertDetails.GetSerial())
	} else if !hmac.Equal(leafCertDetails.GetKey(), staticDecrypted) {
		return fmt.Errorf("cert key doesn't match decrypted static")
	} else if err = checkCertValidity(&leafCertDetails); err != nil {
		return fmt.Errorf("leaf cert cert %w", err)
	}
	return nil
}
