package client

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"strconv"

	"go.mau.fi/libsignal/ecc"
)

const (
	ctStop      byte = 0
	ctBoolTrue  byte = 1
	ctBoolFalse byte = 2
	ctByte      byte = 3
	ctI16       byte = 4
	ctI32       byte = 5
	ctI64       byte = 6
	ctDouble    byte = 7
	ctBinary    byte = 8
	ctList      byte = 9
	ctSet       byte = 10
	ctMap       byte = 11
	ctStruct    byte = 12
)

// RTCHeader holds decoded fields from com.facebook.fbwebrtc.multiway.RtcMessageHeader.
type RTCHeader struct {
	Type               int32  `json:"type"`
	ConferenceName     string `json:"conference_name,omitempty"`
	TransactionID      string `json:"transaction_id,omitempty"`
	ResponseStatusCode int16  `json:"response_status_code,omitempty"`
	ServerInfoData     string `json:"server_info_data,omitempty"`
	StatusCode         int32             `json:"status_code,omitempty"`
	ExtraMap           map[string]string `json:"extra_map,omitempty"`
	Seq                int64             `json:"seq,omitempty"`
	ClientSessionID    string            `json:"client_session_id,omitempty"`
	ConferenceType     int32             `json:"conference_type,omitempty"`
	ErrorMessage       string            `json:"error_message,omitempty"`
	RecipientID        string            `json:"recipient_id,omitempty"`
	Version            int32  `json:"version,omitempty"`
	TimestampMs        int64  `json:"timestamp_ms,omitempty"`
	SenderID           string `json:"sender_id,omitempty"`
}

// RTCTurnInfo holds TURN server endpoint and credentials from Multiway RelayInfo.
type RTCTurnInfo struct {
	IPv4     string `json:"ipv4,omitempty"`
	IPv6     string `json:"ipv6,omitempty"`
	UDPPort  int32  `json:"udp_port,omitempty"`
	TCPPort  int32  `json:"tcp_port,omitempty"`
	TLSPort  int32  `json:"tls_port,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// RTCRingRequest holds decoded fields from com.facebook.fbwebrtc.multiway.RingRequest.
type RTCRingRequest struct {
	CallerID     string       `json:"caller_id,omitempty"`
	Participants []string     `json:"participants,omitempty"`
	RingType     int32        `json:"ring_type"`
	E2eeMode     int32        `json:"e2ee_mode,omitempty"`
	E2eeRequired bool         `json:"e2ee_required"`
	Turn         *RTCTurnInfo `json:"turn,omitempty"`
}

// RTCDismissRequest holds decoded fields from com.facebook.fbwebrtc.multiway.DismissRequest.
type RTCDismissRequest struct {
	Reason     int32  `json:"reason"`
	ReasonText string `json:"reason_text,omitempty"`
}

// RTCIceCandidate holds a decoded trickle ICE candidate from IceCandidateRequest (#6).
type RTCIceCandidate struct {
	Candidate  string `json:"candidate"`
	MLineIndex int64  `json:"m_line_index"`
	Mid        string `json:"mid,omitempty"`
}

// RTCMessage represents a decoded Multiway signaling envelope.
type RTCMessage struct {
	Header             RTCHeader          `json:"header"`
	BodyType           int16              `json:"body_type"`
	Ring               *RTCRingRequest    `json:"ring,omitempty"`
	Dismiss            *RTCDismissRequest `json:"dismiss,omitempty"`
	JoinSDP            string             `json:"join_sdp,omitempty"`
	JoinRemoteOfferSDP string             `json:"join_remote_offer_sdp,omitempty"`
	SMUPrAnswer        string             `json:"smu_pr_answer,omitempty"`
	SMUAnswer          string             `json:"smu_answer,omitempty"`
	IceCandidates      []RTCIceCandidate  `json:"ice_candidates,omitempty"`
	MediaUpdates             map[int32]string   `json:"-"`
	ConferenceVersion           int64            `json:"conference_version,omitempty"`
	ServerMediaUpdateVersion    int64            `json:"server_media_update_version,omitempty"`
	ClientMediaUpdateVersion    int64            `json:"client_media_update_version,omitempty"`
	HasClientMediaUpdateVersion bool             `json:"-"`
	ParticipantStates           map[string]int32 `json:"participant_states,omitempty"`
	DataTopic                string             `json:"data_topic,omitempty"`
	DataPayload        []byte             `json:"data_payload,omitempty"`
	NotifyTopic        string             `json:"notify_topic,omitempty"`
	NotifyVersion      int32              `json:"notify_version,omitempty"`
	PeerE2eeBundles    map[string][]byte  `json:"-"`
}

type compactReader struct {
	b   []byte
	off int
}

func (r *compactReader) readByte() (byte, error) {
	if r.off >= len(r.b) {
		return 0, errors.New("thrift: unexpected EOF")
	}
	v := r.b[r.off]
	r.off++
	return v, nil
}

func (r *compactReader) readVarint() (uint64, error) {
	var res uint64
	var shift uint
	for {
		b, err := r.readByte()
		if err != nil {
			return 0, err
		}
		res |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return res, nil
		}
		shift += 7
		if shift >= 64 {
			return 0, errors.New("thrift: varint overflow")
		}
	}
}

func zigzagDecode(n uint64) int64 {
	return int64(n>>1) ^ -int64(n&1)
}

func (r *compactReader) readFieldHeader(prevID int16) (fid int16, t byte, ok bool, err error) {
	b, err := r.readByte()
	if err != nil {
		return 0, 0, false, err
	}
	if b == ctStop {
		return 0, 0, false, nil
	}
	delta := (b >> 4) & 0x0f
	t = b & 0x0f
	if delta == 0 {
		v, err := r.readVarint()
		if err != nil {
			return 0, 0, false, err
		}
		fid = int16(zigzagDecode(v))
	} else {
		fid = prevID + int16(delta)
	}
	return fid, t, true, nil
}

func (r *compactReader) readI32(t byte) (int32, error) {
	if t != ctI16 && t != ctI32 && t != ctI64 {
		return 0, fmt.Errorf("thrift: expected int type, got %d", t)
	}
	v, err := r.readVarint()
	if err != nil {
		return 0, err
	}
	return int32(zigzagDecode(v)), nil
}

func (r *compactReader) readI64(t byte) (int64, error) {
	if t != ctI16 && t != ctI32 && t != ctI64 {
		return 0, fmt.Errorf("thrift: expected int64 type, got %d", t)
	}
	v, err := r.readVarint()
	if err != nil {
		return 0, err
	}
	return zigzagDecode(v), nil
}

func (r *compactReader) readBool(t byte, inContainer bool) (bool, error) {
	if inContainer {
		b, err := r.readByte()
		return b != 0, err
	}
	return t == ctBoolTrue, nil
}

func (r *compactReader) readBytes(t byte) ([]byte, error) {
	if t != ctBinary {
		return nil, fmt.Errorf("thrift: expected binary type, got %d", t)
	}
	n, err := r.readVarint()
	if err != nil {
		return nil, err
	}
	if n > uint64(len(r.b)-r.off) {
		return nil, errors.New("thrift: binary length exceeds buffer")
	}
	out := make([]byte, int(n))
	copy(out, r.b[r.off:r.off+int(n)])
	r.off += int(n)
	return out, nil
}

func (r *compactReader) readString(t byte) (string, error) {
	raw, err := r.readBytes(t)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (r *compactReader) readListHeader() (elemType byte, size int, err error) {
	hdr, err := r.readByte()
	if err != nil {
		return 0, 0, err
	}
	sz := int((hdr >> 4) & 0x0f)
	elemType = hdr & 0x0f
	if sz == 15 {
		v, err := r.readVarint()
		if err != nil {
			return 0, 0, err
		}
		sz = int(v)
	}
	return elemType, sz, nil
}

func (r *compactReader) readMapHeader() (keyType, valType byte, size int, err error) {
	sz, err := r.readVarint()
	if err != nil {
		return 0, 0, 0, err
	}
	if sz == 0 {
		return 0, 0, 0, nil
	}
	kv, err := r.readByte()
	if err != nil {
		return 0, 0, 0, err
	}
	return (kv >> 4) & 0x0f, kv & 0x0f, int(sz), nil
}

func (r *compactReader) skipValue(t byte, inContainer bool) error {
	switch t {
	case ctBoolTrue, ctBoolFalse:
		if inContainer {
			_, err := r.readByte()
			return err
		}
		return nil
	case ctByte:
		_, err := r.readByte()
		return err
	case ctI16, ctI32, ctI64:
		_, err := r.readVarint()
		return err
	case ctDouble:
		if r.off+8 > len(r.b) {
			return errors.New("thrift: unexpected EOF in double")
		}
		r.off += 8
		return nil
	case ctBinary:
		n, err := r.readVarint()
		if err != nil {
			return err
		}
		if n > uint64(len(r.b)-r.off) {
			return errors.New("thrift: binary skip exceeds buffer")
		}
		r.off += int(n)
		return nil
	case ctList, ctSet:
		et, sz, err := r.readListHeader()
		if err != nil {
			return err
		}
		for i := 0; i < sz; i++ {
			if err := r.skipValue(et, true); err != nil {
				return err
			}
		}
		return nil
	case ctMap:
		sz, err := r.readVarint()
		if err != nil {
			return err
		}
		if sz == 0 {
			return nil
		}
		kv, err := r.readByte()
		if err != nil {
			return err
		}
		kt := (kv >> 4) & 0x0f
		vt := kv & 0x0f
		for i := uint64(0); i < sz; i++ {
			if err := r.skipValue(kt, true); err != nil {
				return err
			}
			if err := r.skipValue(vt, true); err != nil {
				return err
			}
		}
		return nil
	case ctStruct:
		var prev int16
		for {
			fid, ft, ok, err := r.readFieldHeader(prev)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			prev = fid
			if err := r.skipValue(ft, false); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("thrift: unknown compact type %d", t)
	}
}

func (r *compactReader) readStructFields(fn func(fid int16, t byte) (handled bool, err error)) error {
	var prev int16
	for {
		fid, ft, ok, err := r.readFieldHeader(prev)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		prev = fid
		handled, err := fn(fid, ft)
		if err != nil {
			return err
		}
		if !handled {
			if err := r.skipValue(ft, false); err != nil {
				return err
			}
		}
	}
}

// DecodeSignalingMessage decodes a SignalingMessageToClient frame payload (after DGW framing).
func DecodeSignalingMessage(frame []byte) (*RTCMessage, error) {
	r := &compactReader{b: frame}
	var inner []byte
	err := r.readStructFields(func(fid int16, t byte) (bool, error) {
		if fid == 1 && t == ctBinary {
			var err error
			inner, err = r.readBytes(t)
			return true, err
		}
		return false, nil
	})
	if err != nil {
		return nil, fmt.Errorf("outer signaling struct: %w", err)
	}
	if len(inner) == 0 {
		return nil, errors.New("outer signaling struct missing payload field #1")
	}

	ir := &compactReader{b: inner}
	msg := &RTCMessage{}
	if err := decodeHeader(ir, &msg.Header); err != nil {
		return nil, fmt.Errorf("rtc header: %w", err)
	}
	if err := decodeBody(ir, msg); err != nil {
		return nil, fmt.Errorf("rtc body: %w", err)
	}
	return msg, nil
}

func decodeHeader(r *compactReader, h *RTCHeader) error {
	return r.readStructFields(func(fid int16, t byte) (bool, error) {
		var err error
		switch fid {
		case 1:
			h.Type, err = r.readI32(t)
		case 2:
			h.ConferenceName, err = r.readString(t)
		case 3:
			h.TransactionID, err = r.readString(t)
		case 4:
			var v int32
			v, err = r.readI32(t)
			h.ResponseStatusCode = int16(v)
		case 5:
			h.ServerInfoData, err = r.readString(t)
		case 6:
			h.StatusCode, err = r.readI32(t)
		case 7:
			if t != ctMap {
				return false, nil
			}
			var sz uint64
			sz, err = r.readVarint()
			if err == nil && sz > 0 {
				var kv byte
				kv, err = r.readByte()
				if err == nil {
					kt, vt := (kv>>4)&0x0f, kv&0x0f
					for i := uint64(0); i < sz; i++ {
						if kt == ctBinary && vt == ctBinary {
							k, kErr := r.readString(kt)
							if kErr != nil {
								err = kErr
								break
							}
							v, vErr := r.readString(vt)
							if vErr != nil {
								err = vErr
								break
							}
							if h.ExtraMap == nil {
								h.ExtraMap = make(map[string]string, sz)
							}
							h.ExtraMap[k] = v
						} else {
							if sErr := r.skipValue(kt, true); sErr != nil {
								err = sErr
								break
							}
							if sErr := r.skipValue(vt, true); sErr != nil {
								err = sErr
								break
							}
						}
					}
				}
			}
		case 8:
			h.Seq, err = r.readI64(t)
		case 9:
			h.ClientSessionID, err = r.readString(t)
		case 10:
			h.ErrorMessage, err = r.readString(t)
		case 13:
			h.ConferenceType, err = r.readI32(t)
		case 15:
			var s string
			s, err = r.readString(t)
			if h.ErrorMessage == "" {
				h.ErrorMessage = s
			}
		case 17:
			h.RecipientID, err = r.readString(t)
		case 18:
			h.Version, err = r.readI32(t)
		case 19:
			h.TimestampMs, err = r.readI64(t)
		case 20:
			if t != ctStruct {
				return false, nil
			}
			err = r.readStructFields(func(sfid int16, st byte) (bool, error) {
				if sfid == 1 && st == ctBinary {
					var sErr error
					h.SenderID, sErr = r.readString(st)
					return true, sErr
				}
				return false, nil
			})
		default:
			return false, nil
		}
		return true, err
	})
}

func decodeBody(r *compactReader, msg *RTCMessage) error {
	return r.readStructFields(func(fid int16, t byte) (bool, error) {
		if msg.BodyType == 0 {
			msg.BodyType = fid
		}
		switch fid {
		case 2: // JoinResponse
			if t != ctStruct {
				return false, nil
			}
			var sdp, remoteOfferSDP string
			var bundles map[string][]byte
			err := r.readStructFields(func(jf int16, jt byte) (bool, error) {
				if (jf == 1 || jf == 11) && jt == ctStruct {
					return true, r.readStructFields(func(sf int16, st byte) (bool, error) {
						if sf == 1 && st == ctBinary {
							s, sErr := r.readString(st)
							if jf == 1 {
								sdp = s
							} else {
								remoteOfferSDP = s
							}
							return true, sErr
						}
						return false, nil
					})
				}
				if jf == 8 && jt == ctMap {
					parsed, mErr := decodeSyncPayloadE2eeBundles(r)
					if len(parsed) > 0 {
						bundles = parsed
					}
					return true, mErr
				}
				if jt == ctStruct && sdp == "" {
					return true, r.readStructFields(func(sf int16, st byte) (bool, error) {
						if sf == 1 && st == ctBinary && sdp == "" {
							s, sErr := r.readString(st)
							if len(s) >= 3 && s[:3] == "v=0" {
								sdp = s
							}
							return true, sErr
						}
						return false, nil
					})
				}
				return false, nil
			})
			msg.JoinSDP = sdp
			msg.JoinRemoteOfferSDP = remoteOfferSDP
			msg.PeerE2eeBundles = bundles
			return true, err
		case 3: // ServerMediaUpdateRequest
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(sf int16, st byte) (bool, error) {
				switch {
				case sf == 2:
					v, vErr := r.readI64(st)
					msg.ServerMediaUpdateVersion = v
					return true, vErr
				case (sf == 4 || sf == 6 || sf == 9) && st == ctStruct:
					return true, r.readStructFields(func(sdf int16, sdt byte) (bool, error) {
						if sdf == 1 && sdt == ctBinary {
							s, sErr := r.readString(sdt)
							if s != "" {
								switch sf {
								case 4:
									msg.JoinRemoteOfferSDP = s
								case 6:
									msg.SMUAnswer = s
								case 9:
									msg.SMUPrAnswer = s
								}
							}
							return true, sErr
						}
						return false, nil
					})
				case sf == 10 && st == ctMap:
					parsed, mErr := decodeSyncPayloadE2eeBundles(r)
					if len(parsed) > 0 {
						msg.PeerE2eeBundles = parsed
					}
					return true, mErr
				case sf == 16 && st == ctStruct:
					updates, uErr := decodeSessionDescriptionUpdate(r)
					if len(updates) > 0 {
						msg.MediaUpdates = updates
					}
					return true, uErr
				default:
					return false, nil
				}
			})
		case 6: // IceCandidateRequest
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(cf int16, ct byte) (bool, error) {
				if cf != 1 || ct != ctList {
					return false, nil
				}
				et, sz, lErr := r.readListHeader()
				if lErr != nil {
					return true, lErr
				}
				for i := 0; i < sz; i++ {
					if et != ctStruct {
						if sErr := r.skipValue(et, true); sErr != nil {
							return true, sErr
						}
						continue
					}
					var c RTCIceCandidate
					if sErr := r.readStructFields(func(ef int16, eT byte) (bool, error) {
						var e error
						switch {
						case ef == 1 && eT == ctBinary:
							c.Candidate, e = r.readString(eT)
						case ef == 2 && (eT == ctI64 || eT == ctI32 || eT == ctI16):
							c.MLineIndex, e = r.readI64(eT)
						case ef == 2 && eT == ctBinary:
							var v string
							v, e = r.readString(eT)
							c.MLineIndex, _ = strconv.ParseInt(v, 10, 64)
						case ef == 3 && eT == ctBinary:
							c.Mid, e = r.readString(eT)
						default:
							return false, nil
						}
						return true, e
					}); sErr != nil {
						return true, sErr
					}
					if c.Candidate != "" {
						msg.IceCandidates = append(msg.IceCandidates, c)
					}
				}
				return true, nil
			})
		case 8: // RingRequest
			if t != ctStruct {
				return false, nil
			}
			ring, err := decodeRingRequest(r)
			msg.Ring = ring
			return true, err
		case 10: // DismissRequest
			if t != ctStruct {
				return false, nil
			}
			dis, err := decodeDismissRequest(r)
			msg.Dismiss = dis
			return true, err
		case 11: // ConferenceStateRequest
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(cf int16, ct byte) (bool, error) {
				switch {
				case cf == 1:
					v, cErr := r.readI64(ct)
					msg.ConferenceVersion = v
					return true, cErr
				case cf == 2 && ct == ctMap:
					kt, vt, sz, mErr := r.readMapHeader()
					if mErr != nil {
						return true, mErr
					}
					for i := 0; i < sz; i++ {
						if kt != ctBinary || vt != ctStruct {
							if sErr := r.skipValue(kt, true); sErr != nil {
								return true, sErr
							}
							if sErr := r.skipValue(vt, true); sErr != nil {
								return true, sErr
							}
							continue
						}
						pid, pErr := r.readString(kt)
						if pErr != nil {
							return true, pErr
						}
						var state int32
						var hasState bool
						if sErr := r.readStructFields(func(pf int16, pt byte) (bool, error) {
							if pf == 1 {
								v, stErr := r.readI32(pt)
								state = v
								hasState = true
								return true, stErr
							}
							return false, nil
						}); sErr != nil {
							return true, sErr
						}
						if pid != "" && hasState {
							if msg.ParticipantStates == nil {
								msg.ParticipantStates = make(map[string]int32, sz)
							}
							msg.ParticipantStates[pid] = state
						}
					}
					return true, nil
				default:
					return false, nil
				}
			})
		case 16: // ClientMediaUpdateResponse
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(cf int16, ct byte) (bool, error) {
				if (cf == 1 || (cf == 2 && !msg.HasClientMediaUpdateVersion)) && (ct == ctI16 || ct == ctI32 || ct == ctI64) {
					v, cErr := r.readI64(ct)
					if cErr == nil {
						msg.ClientMediaUpdateVersion = v
						msg.HasClientMediaUpdateVersion = true
					}
					return true, cErr
				}
				return false, nil
			})
		case 17: // DataMessageRequest
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(df int16, dt byte) (bool, error) {
				if df == 1 && dt == ctStruct {
					return true, r.readStructFields(func(dmf int16, dmt byte) (bool, error) {
						if dmf == 3 && dmt == ctStruct {
							return true, r.readStructFields(func(dbf int16, dbt byte) (bool, error) {
								if dbf == 1 && dbt == ctStruct {
									return true, r.readStructFields(func(gf int16, gt byte) (bool, error) {
										switch gf {
										case 1:
											s, gErr := r.readString(gt)
											msg.DataTopic = s
											return true, gErr
										case 2:
											b, gErr := r.readBytes(gt)
											msg.DataPayload = b
											return true, gErr
										default:
											return false, nil
										}
									})
								}
								return false, nil
							})
						}
						return false, nil
					})
				}
				return false, nil
			})
		case 32: // NotifyRequest
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(nf int16, nt byte) (bool, error) {
				switch nf {
				case 2:
					s, nErr := r.readString(nt)
					msg.NotifyTopic = s
					return true, nErr
				case 3:
					v, nErr := r.readI32(nt)
					msg.NotifyVersion = v
					return true, nErr
				default:
					return false, nil
				}
			})
		default:
			return false, nil
		}
	})
}

func decodeSessionDescriptionUpdate(r *compactReader) (map[int32]string, error) {
	var out map[int32]string
	err := r.readStructFields(func(fid int16, t byte) (bool, error) {
		if fid != 1 || t != ctMap {
			return false, nil
		}
		kt, vt, sz, mErr := r.readMapHeader()
		if mErr != nil {
			return true, mErr
		}
		for i := 0; i < sz; i++ {
			if (kt != ctI32 && kt != ctI16) || vt != ctStruct {
				if sErr := r.skipValue(kt, true); sErr != nil {
					return true, sErr
				}
				if sErr := r.skipValue(vt, true); sErr != nil {
					return true, sErr
				}
				continue
			}
			mid, kErr := r.readI32(kt)
			if kErr != nil {
				return true, kErr
			}
			var sectionSDP string
			if sErr := r.readStructFields(func(sf int16, st byte) (bool, error) {
				if sf == 1 && st == ctBinary {
					var sErr2 error
					sectionSDP, sErr2 = r.readString(st)
					return true, sErr2
				}
				return false, nil
			}); sErr != nil {
				return true, sErr
			}
			if sectionSDP != "" {
				if out == nil {
					out = make(map[int32]string, sz)
				}
				out[mid] = sectionSDP
			}
		}
		return true, nil
	})
	return out, err
}

func decodeSyncPayloadE2eeBundles(r *compactReader) (map[string][]byte, error) {
	kt, vt, sz, err := r.readMapHeader()
	if err != nil {
		return nil, err
	}
	var bundles map[string][]byte
	for i := 0; i < sz; i++ {
		if kt != ctBinary || vt != ctStruct {
			if sErr := r.skipValue(kt, true); sErr != nil {
				return bundles, sErr
			}
			if sErr := r.skipValue(vt, true); sErr != nil {
				return bundles, sErr
			}
			continue
		}
		k, kErr := r.readString(kt)
		if kErr != nil {
			return bundles, kErr
		}
		var stateData []byte
		if sErr := r.readStructFields(func(sf int16, st byte) (bool, error) {
			if sf == 2 && st == ctBinary {
				var bErr error
				stateData, bErr = r.readBytes(st)
				return true, bErr
			}
			return false, nil
		}); sErr != nil {
			return bundles, sErr
		}
		if k == "E2eeState" && len(stateData) > 0 {
			parsed, pErr := decodeJoinResponseE2eeBundles(stateData)
			if pErr == nil && len(parsed) > 0 {
				bundles = parsed
			}
		}
	}
	return bundles, nil
}

func decodeRingRequest(r *compactReader) (*RTCRingRequest, error) {
	ring := &RTCRingRequest{}
	err := r.readStructFields(func(fid int16, t byte) (bool, error) {
		switch fid {
		case 1:
			v, err := r.readString(t)
			ring.CallerID = v
			return true, err
		case 2:
			if t != ctSet && t != ctList {
				return false, nil
			}
			et, sz, err := r.readListHeader()
			if err != nil {
				return true, err
			}
			for i := 0; i < sz; i++ {
				if et == ctBinary {
					s, err := r.readString(et)
					if err != nil {
						return true, err
					}
					ring.Participants = append(ring.Participants, s)
				} else if err := r.skipValue(et, true); err != nil {
					return true, err
				}
			}
			return true, nil
		case 4:
			v, err := r.readI32(t)
			ring.RingType = v
			return true, err
		case 16: // E2eeEnforcement
			if t != ctStruct {
				return false, nil
			}
			err := r.readStructFields(func(ef int16, et byte) (bool, error) {
				switch ef {
				case 1:
					v, err := r.readI32(et)
					ring.E2eeMode = v
					return true, err
				case 2:
					b, err := r.readBool(et, false)
					ring.E2eeRequired = b
					return true, err
				default:
					return false, nil
				}
			})
			return true, err
		case 20: // RelayInfo
			if t != ctStruct {
				return false, nil
			}
			turn, err := decodeRelayInfo(r)
			ring.Turn = turn
			return true, err
		default:
			return false, nil
		}
	})
	return ring, err
}

func decodeRelayInfo(r *compactReader) (*RTCTurnInfo, error) {
	turn := &RTCTurnInfo{}
	var hasTurn bool
	err := r.readStructFields(func(fid int16, t byte) (bool, error) {
		switch fid {
		case 1: // list<TurnInfo>
			if t != ctList {
				return false, nil
			}
			et, sz, err := r.readListHeader()
			if err != nil {
				return true, err
			}
			for i := 0; i < sz; i++ {
				if et == ctStruct && !hasTurn {
					hasTurn = true
					if err := decodeTurnInfo(r, turn); err != nil {
						return true, err
					}
				} else if err := r.skipValue(et, true); err != nil {
					return true, err
				}
			}
			return true, nil
		case 3:
			v, err := r.readString(t)
			turn.Username = v
			return true, err
		case 4:
			v, err := r.readString(t)
			turn.Password = v
			return true, err
		default:
			return false, nil
		}
	})
	if err != nil {
		return nil, err
	}
	if !hasTurn && turn.Username == "" && turn.Password == "" {
		return nil, nil
	}
	return turn, nil
}

func decodeTurnInfo(r *compactReader, turn *RTCTurnInfo) error {
	return r.readStructFields(func(fid int16, t byte) (bool, error) {
		switch fid {
		case 1:
			raw, err := r.readBytes(t)
			if err != nil {
				return true, err
			}
			if len(raw) == 4 {
				turn.IPv4 = net.IP(raw).String()
			}
			return true, nil
		case 2:
			raw, err := r.readBytes(t)
			if err != nil {
				return true, err
			}
			if len(raw) == 16 {
				turn.IPv6 = net.IP(raw).String()
			}
			return true, nil
		case 3:
			v, err := r.readI32(t)
			turn.UDPPort = v
			return true, err
		case 5:
			v, err := r.readI32(t)
			turn.TCPPort = v
			return true, err
		case 7:
			v, err := r.readI32(t)
			turn.TLSPort = v
			return true, err
		default:
			return false, nil
		}
	})
}

func decodeDismissRequest(r *compactReader) (*RTCDismissRequest, error) {
	dis := &RTCDismissRequest{}
	err := r.readStructFields(func(fid int16, t byte) (bool, error) {
		switch fid {
		case 1:
			v, err := r.readI32(t)
			dis.Reason = v
			return true, err
		case 2:
			v, err := r.readString(t)
			dis.ReasonText = v
			return true, err
		default:
			return false, nil
		}
	})
	return dis, err
}

// DecodeE2eeKeyData extracts the sender endpoint ID and Signal ciphertext from an E2eeKey DataMessage payload.
func DecodeE2eeKeyData(payload []byte) (sender string, preKeyMsg []byte, signalMsg []byte, err error) {
	r := &compactReader{b: payload}
	err = r.readStructFields(func(fid int16, t byte) (bool, error) {
		switch fid {
		case 1:
			s, rErr := r.readString(t)
			sender = s
			return true, rErr
		case 2:
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(sf int16, st byte) (bool, error) {
				if sf == 2 {
					b, rErr := r.readBytes(st)
					signalMsg = b
					return true, rErr
				}
				return false, nil
			})
		case 3:
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(sf int16, st byte) (bool, error) {
				if sf == 2 {
					inner, rErr := r.readBytes(st)
					if rErr != nil {
						return true, rErr
					}
					ir := &compactReader{b: inner}
					return true, ir.readStructFields(func(inf int16, intype byte) (bool, error) {
						if inf == 2 {
							b, bErr := ir.readBytes(intype)
							preKeyMsg = b
							return true, bErr
						}
						return false, nil
					})
				}
				return false, nil
			})
		default:
			return false, nil
		}
	})
	return sender, preKeyMsg, signalMsg, err
}

// PeerPreKeyBundle holds Signal public keys decoded from a remote participant's E2eeState entry.
type PeerPreKeyBundle struct {
	IdentityKey    []byte
	SignedPreKey   []byte
	SignedPreKeyID int32
	SignedSig      []byte
	OneTimePreKey  []byte
	OneTimePreKeyID int32
}

func decodeJoinResponseE2eeBundles(stateData []byte) (map[string][]byte, error) {
	r := &compactReader{b: stateData}
	out := make(map[string][]byte)
	err := r.readStructFields(func(fid int16, t byte) (bool, error) {
		if fid != 5 || t != ctMap {
			return false, nil
		}
		kt, vt, sz, mErr := r.readMapHeader()
		if mErr != nil {
			return true, mErr
		}
		for i := 0; i < sz; i++ {
			if kt != ctBinary || vt != ctStruct {
				if sErr := r.skipValue(kt, true); sErr != nil {
					return true, sErr
				}
				if sErr := r.skipValue(vt, true); sErr != nil {
					return true, sErr
				}
				continue
			}
			ep, kErr := r.readString(kt)
			if kErr != nil {
				return true, kErr
			}
			var bundle []byte
			if sErr := r.readStructFields(func(pf int16, pt byte) (bool, error) {
				if pf == 1 && pt == ctBinary {
					var bErr error
					bundle, bErr = r.readBytes(pt)
					return true, bErr
				}
				return false, nil
			}); sErr != nil {
				return true, sErr
			}
			if ep != "" && len(bundle) > 0 {
				out[ep] = bundle
			}
		}
		return true, nil
	})
	return out, err
}

// DecodePreKeyBundle parses a Thrift Compact PreKeyBundle blob carried inside E2eeState.
func DecodePreKeyBundle(data []byte) (*PeerPreKeyBundle, error) {
	r := &compactReader{b: data}
	b := &PeerPreKeyBundle{}
	err := r.readStructFields(func(fid int16, t byte) (bool, error) {
		switch fid {
		case 4:
			v, rErr := r.readBytes(t)
			b.IdentityKey = v
			return true, rErr
		case 5:
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(sf int16, st byte) (bool, error) {
				switch sf {
				case 2:
					if st != ctStruct {
						return false, nil
					}
					return true, r.readStructFields(func(kf int16, kt byte) (bool, error) {
						switch kf {
						case 2:
							v, rErr := r.readBytes(kt)
							b.SignedPreKey = v
							return true, rErr
						case 3:
							id, rErr := r.readI32(kt)
							b.SignedPreKeyID = id
							return true, rErr
						default:
							return false, nil
						}
					})
				case 3:
					v, rErr := r.readBytes(st)
					b.SignedSig = v
					return true, rErr
				default:
					return false, nil
				}
			})
		case 6:
			if t != ctStruct {
				return false, nil
			}
			return true, r.readStructFields(func(sf int16, st byte) (bool, error) {
				switch sf {
				case 2:
					v, rErr := r.readBytes(st)
					b.OneTimePreKey = v
					return true, rErr
				case 3:
					id, rErr := r.readI32(st)
					b.OneTimePreKeyID = id
					return true, rErr
				default:
					return false, nil
				}
			})
		default:
			return false, nil
		}
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// EncodeE2eeKeyData encodes a Signal ciphertext into an E2eeKey DataMessage payload.
func EncodeE2eeKeyData(selfEndpointID string, ciphertext []byte, isPreKey bool) []byte {
	w := &compactWriter{}
	w.writeString(1, selfEndpointID)
	if isPreKey {
		inner := &compactWriter{}
		inner.writeI64(1, 1)
		inner.writeBytes(2, ciphertext)
		inner.writeI64(3, 7)
		inner.stop()
		w.writeStruct(3, func(sub *compactWriter) {
			sub.writeBytes(2, inner.b)
			sub.writeI16(3, 2)
			sub.writeI64(4, 1)
			sub.writeString(5, "")
		})
	} else {
		w.writeStruct(2, func(sub *compactWriter) {
			sub.writeI64(1, 1)
			sub.writeBytes(2, ciphertext)
		})
	}
	w.stop()
	return w.b
}

type compactWriter struct {
	b    []byte
	prev int16
}

func (w *compactWriter) writeVarint(v uint64) {
	for v >= 0x80 {
		w.b = append(w.b, byte(v)|0x80)
		v >>= 7
	}
	w.b = append(w.b, byte(v))
}

func zigzagEncode(v int64) uint64 {
	return uint64((v << 1) ^ (v >> 63))
}

func (w *compactWriter) writeFieldHeader(fid int16, t byte) {
	delta := fid - w.prev
	if delta > 0 && delta <= 15 {
		w.b = append(w.b, byte(delta<<4)|t)
	} else {
		w.b = append(w.b, t)
		w.writeVarint(zigzagEncode(int64(fid)))
	}
	w.prev = fid
}

func (w *compactWriter) writeI16(fid int16, v int16) {
	w.writeFieldHeader(fid, ctI16)
	w.writeVarint(zigzagEncode(int64(v)))
}

func (w *compactWriter) writeI32(fid int16, v int32) {
	w.writeFieldHeader(fid, ctI32)
	w.writeVarint(zigzagEncode(int64(v)))
}

func (w *compactWriter) writeI64(fid int16, v int64) {
	w.writeFieldHeader(fid, ctI64)
	w.writeVarint(zigzagEncode(v))
}

func (w *compactWriter) writeString(fid int16, s string) {
	w.writeBytes(fid, []byte(s))
}

func (w *compactWriter) writeBytes(fid int16, data []byte) {
	w.writeFieldHeader(fid, ctBinary)
	w.writeVarint(uint64(len(data)))
	w.b = append(w.b, data...)
}

func (w *compactWriter) writeStruct(fid int16, fn func(sub *compactWriter)) {
	w.writeFieldHeader(fid, ctStruct)
	sub := &compactWriter{}
	fn(sub)
	sub.stop()
	w.b = append(w.b, sub.b...)
}

func (w *compactWriter) writeEmptySet(fid int16, elemType byte) {
	w.writeFieldHeader(fid, ctSet)
	w.b = append(w.b, elemType)
}

func (w *compactWriter) writeBool(fid int16, v bool) {
	if v {
		w.writeFieldHeader(fid, ctBoolTrue)
	} else {
		w.writeFieldHeader(fid, ctBoolFalse)
	}
}

func (w *compactWriter) writeSeqHeader(fid int16, containerType byte, size int, elemType byte) {
	w.writeFieldHeader(fid, containerType)
	if size < 15 {
		w.b = append(w.b, byte(size<<4)|elemType)
	} else {
		w.b = append(w.b, 0xf0|elemType)
		w.writeVarint(uint64(size))
	}
}

func (w *compactWriter) writeSetI32(fid int16, vals []int32) {
	w.writeSeqHeader(fid, ctSet, len(vals), ctI32)
	for _, v := range vals {
		w.writeVarint(zigzagEncode(int64(v)))
	}
}

func (w *compactWriter) writeSetString(fid int16, vals []string) {
	w.writeSeqHeader(fid, ctSet, len(vals), ctBinary)
	for _, v := range vals {
		w.writeVarint(uint64(len(v)))
		w.b = append(w.b, v...)
	}
}

func (w *compactWriter) writeMapStringBool(fid int16, m map[string]bool) {
	w.writeFieldHeader(fid, ctMap)
	w.writeVarint(uint64(len(m)))
	if len(m) == 0 {
		return
	}
	w.b = append(w.b, (ctBinary<<4)|ctBoolTrue)
	for k, v := range m {
		w.writeVarint(uint64(len(k)))
		w.b = append(w.b, k...)
		if v {
			w.b = append(w.b, 1)
		} else {
			w.b = append(w.b, 0)
		}
	}
}

func (w *compactWriter) writeMapStringStruct(fid int16, key string, fn func(sub *compactWriter)) {
	w.writeMapStringStructs(fid, []struct {
		key string
		fn  func(sub *compactWriter)
	}{{key: key, fn: fn}})
}

func (w *compactWriter) writeMapStringStructs(fid int16, entries []struct {
	key string
	fn  func(sub *compactWriter)
}) {
	w.writeFieldHeader(fid, ctMap)
	w.writeVarint(uint64(len(entries)))
	w.b = append(w.b, (ctBinary<<4)|ctStruct)
	for _, e := range entries {
		w.writeVarint(uint64(len(e.key)))
		w.b = append(w.b, e.key...)
		sub := &compactWriter{}
		e.fn(sub)
		sub.stop()
		w.b = append(w.b, sub.b...)
	}
}

func (w *compactWriter) writeListStruct(fid int16, count int, fn func(idx int, sub *compactWriter)) {
	w.writeSeqHeader(fid, ctList, count, ctStruct)
	for i := 0; i < count; i++ {
		sub := &compactWriter{}
		fn(i, sub)
		sub.stop()
		w.b = append(w.b, sub.b...)
	}
}

func (w *compactWriter) writeListI16(fid int16, vals []int16) {
	w.writeSeqHeader(fid, ctList, len(vals), ctI16)
	for _, v := range vals {
		w.writeVarint(zigzagEncode(int64(v)))
	}
}

func (w *compactWriter) writeListI32(fid int16, vals []int32) {
	w.writeSeqHeader(fid, ctList, len(vals), ctI32)
	for _, v := range vals {
		w.writeVarint(zigzagEncode(int64(v)))
	}
}

func (w *compactWriter) writeEmptyMap(fid int16) {
	w.writeFieldHeader(fid, ctMap)
	w.writeVarint(0)
}

type syncStateEntry struct {
	Key     string
	Version int32
	Data    []byte
}

func (w *compactWriter) writeMapStringStates(fid int16, entries []syncStateEntry) {
	w.writeFieldHeader(fid, ctMap)
	w.writeVarint(uint64(len(entries)))
	if len(entries) == 0 {
		return
	}
	w.b = append(w.b, (ctBinary<<4)|ctStruct)
	for _, e := range entries {
		w.writeVarint(uint64(len(e.Key)))
		w.b = append(w.b, e.Key...)
		sub := &compactWriter{}
		sub.writeI32(1, e.Version)
		sub.writeBytes(2, e.Data)
		sub.stop()
		w.b = append(w.b, sub.b...)
	}
}

// RTCCallKeys holds ephemeral Curve25519 keys for an E2EE mode-2 call.
type RTCCallKeys struct {
	Identity      *ecc.ECKeyPair
	SignedPreKey  *ecc.ECKeyPair
	OneTimePreKey *ecc.ECKeyPair
	SignedSig     [64]byte
}

// GenerateCallKeys creates a fresh Curve25519 identity/prekey bundle for a call.
func GenerateCallKeys() (*RTCCallKeys, error) {
	id, err := ecc.GenerateKeyPair()
	if err != nil {
		return nil, err
	}
	spk, err := ecc.GenerateKeyPair()
	if err != nil {
		return nil, err
	}
	opk, err := ecc.GenerateKeyPair()
	if err != nil {
		return nil, err
	}
	sig := ecc.CalculateSignature(id.PrivateKey(), spk.PublicKey().Serialize())
	return &RTCCallKeys{
		Identity:      id,
		SignedPreKey:  spk,
		OneTimePreKey: opk,
		SignedSig:     sig,
	}, nil
}

func encodePreKeyBundle(keys *RTCCallKeys) []byte {
	if keys == nil {
		return []byte{}
	}
	w := &compactWriter{}
	w.writeStruct(2, func(sub *compactWriter) {
		sub.writeI64(2, 0)
		sub.writeBytes(3, []byte{})
	})
	w.writeBytes(3, []byte{})
	w.writeBytes(4, keys.Identity.PublicKey().Serialize())
	w.writeStruct(5, func(sub *compactWriter) {
		sub.writeStruct(2, func(k *compactWriter) {
			k.writeBytes(2, keys.SignedPreKey.PublicKey().Serialize())
			k.writeI32(3, 1)
		})
		sub.writeBytes(3, keys.SignedSig[:])
	})
	w.writeStruct(6, func(sub *compactWriter) {
		sub.writeBytes(2, keys.OneTimePreKey.PublicKey().Serialize())
		sub.writeI32(3, 1)
	})
	w.writeStruct(12, func(sub *compactWriter) {
		sub.writeStruct(2, func(s2 *compactWriter) {
			s2.writeI64(2, 0)
			s2.writeBytes(3, []byte{})
		})
		sub.writeBytes(3, []byte{})
		sub.writeBytes(4, []byte{})
		sub.writeStruct(5, func(s5 *compactWriter) {
			s5.writeStruct(2, func(k *compactWriter) {
				k.writeBytes(2, []byte{})
				k.writeI32(3, 0)
			})
			s5.writeBytes(3, []byte{})
		})
		sub.writeStruct(6, func(s6 *compactWriter) {
			s6.writeBytes(2, []byte{})
			s6.writeI32(3, 0)
		})
	})
	w.stop()
	return w.b
}

// EncodeE2eeState builds the E2eeState SyncPayload blob for Multiway E2EE mode 2.
func EncodeE2eeState(keys *RTCCallKeys, deviceID int32) []byte {
	w := &compactWriter{}
	w.writeBytes(1, encodePreKeyBundle(keys))
	w.writeListI16(2, []int16{2})
	w.writeStruct(3, func(sub *compactWriter) {
		sub.writeListStruct(1, 1, func(_ int, item *compactWriter) {
			item.writeI16(1, 4)
			item.writeI16(2, 7)
		})
	})
	w.writeStruct(4, func(sub *compactWriter) {
		sub.writeI16(1, 0)
		sub.writeBool(3, true)
	})
	w.writeStruct(5, func(sub *compactWriter) {
		sub.writeI16(1, 2)
	})
	w.writeI32(6, deviceID)
	w.writeEmptyMap(7)
	w.writeListI32(8, []int32{0})
	w.stop()
	return w.b
}

func (w *compactWriter) stop() {
	w.b = append(w.b, ctStop)
}

// Keep unused math/binary helpers out while avoiding extra allocations.
var (
	_ = math.Float64bits
	_ = binary.LittleEndian
)

// EncodeSignalingWrapper wraps an inner RtcMultiwayMessage payload in SignalingMessageFromClient.
func EncodeSignalingWrapper(inner []byte) []byte {
	w := &compactWriter{}
	w.writeBytes(1, inner)
	w.writeI32(2, 1)
	w.stop()
	return w.b
}

func writeResponseHeader(w *compactWriter, hdr RTCHeader) {
	w.writeI32(1, hdr.Type)
	if hdr.ConferenceName != "" || hdr.Type == 0 {
		w.writeString(2, hdr.ConferenceName)
	}
	if hdr.TransactionID != "" {
		w.writeString(3, hdr.TransactionID)
	}
	w.writeI16(4, hdr.ResponseStatusCode)
	if hdr.ServerInfoData != "" {
		w.writeString(5, hdr.ServerInfoData)
	}
	if hdr.StatusCode != 0 {
		w.writeI32(6, hdr.StatusCode)
	}
	w.writeI64(8, hdr.Seq)
	if hdr.ClientSessionID != "" {
		w.writeString(9, hdr.ClientSessionID)
	}
	confType := hdr.ConferenceType
	if confType == 0 {
		confType = 15
	}
	w.writeI32(13, confType)
	ver := hdr.Version
	if ver == 0 {
		ver = 5
	}
	w.writeI32(18, ver)
	if hdr.SenderID != "" {
		w.writeStruct(20, func(sub *compactWriter) {
			sub.writeString(1, hdr.SenderID)
		})
	}
	w.writeEmptySet(22, ctI32)
	w.stop()
}

// EncodeRingResponse builds a 200 OK RingResponse for a received RingRequest header.
func EncodeRingResponse(reqHdr RTCHeader, clientSessionID, selfUserID string) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            4,
		ConferenceName:  reqHdr.ConferenceName,
		TransactionID:   reqHdr.TransactionID,
		ServerInfoData:  reqHdr.ServerInfoData,
		StatusCode:      200,
		Seq:             0,
		ClientSessionID: clientSessionID,
		ConferenceType:  reqHdr.ConferenceType,
		Version:         5,
		SenderID:        selfUserID,
	})
	body := &compactWriter{}
	body.writeStruct(9, func(sub *compactWriter) {
		sub.writeI32(2, 0)
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeDismissAck builds a 200 OK ack response for a received DismissRequest.
func EncodeDismissAck(reqHdr RTCHeader, clientSessionID string) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            5,
		ConferenceName:  reqHdr.ConferenceName,
		TransactionID:   reqHdr.TransactionID,
		ServerInfoData:  reqHdr.ServerInfoData,
		StatusCode:      200,
		Seq:             1,
		ClientSessionID: clientSessionID,
		ConferenceType:  reqHdr.ConferenceType,
		Version:         5,
	})
	w.stop() // empty RtcMessageBody
	return EncodeSignalingWrapper(w.b)
}

// EncodeHangupRequest builds a HangupRequest signaling payload.
func EncodeHangupRequest(conferenceName, serverInfoData, txID, clientSessionID, selfUserID string, seq int64, reason int32) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            2,
		ConferenceName:  conferenceName,
		TransactionID:   txID,
		ServerInfoData:  serverInfoData,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  15,
		Version:         5,
		SenderID:        selfUserID,
	})
	body := &compactWriter{}
	body.writeStruct(5, func(sub *compactWriter) {
		sub.writeI32(1, reason)
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeJoinRequest builds a Multiway JoinRequest carrying a WebRTC SDP offer.
// When usersToRing is non-empty, it initiates an outgoing call and rings those peers.
func EncodeJoinRequest(conferenceName, serverInfoData, txID, clientSessionID, selfUserID, peerID, trackID, sdpOffer string, seq int64, e2eeState []byte, usersToRing []string, videoTrackID ...string) []byte {
	vidID := ""
	if len(videoTrackID) > 0 {
		vidID = videoTrackID[0]
	}
	return encodeJoinRequestWithMedia(conferenceName, serverInfoData, txID, clientSessionID, selfUserID, peerID, trackID, sdpOffer, seq, e2eeState, usersToRing, vidID, vidID != "")
}

func encodeJoinRequestWithMedia(conferenceName, serverInfoData, txID, clientSessionID, selfUserID, peerID, trackID, sdpOffer string, seq int64, e2eeState []byte, usersToRing []string, vidID string, videoEnabled bool) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            0,
		ConferenceName:  conferenceName,
		TransactionID:   txID,
		ServerInfoData:  serverInfoData,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  15,
		Version:         5,
		SenderID:        selfUserID,
	})

	var srvInfoVal any
	if serverInfoData != "" {
		srvInfoVal = serverInfoData
	}
	joiningPayload, _ := json.Marshal(map[string]any{
		"call_trigger":      nil,
		"callable_post_id":  nil,
		"calling_tags":      2,
		"group_thread_id":   nil,
		"ig_thread_id":      nil,
		"link_url":          nil,
		"live_broadcast_id": nil,
		"meeting_id":        nil,
		"peer_id":           peerID,
		"server_info_data":  srvInfoVal,
	})

	body := &compactWriter{}
	body.writeStruct(1, func(jr *compactWriter) {
		jr.writeStruct(1, func(sd *compactWriter) {
			sd.writeString(1, sdpOffer)
		})
		jr.writeSetI32(2, []int32{3, 4, 5, 6, 7, 8, 10, 11, 13})
		if len(usersToRing) > 0 {
			jr.writeSetString(3, usersToRing)
		}
		mediaStatus, trackEntries := buildMediaStatusEntries(trackID, true, vidID, videoEnabled)
		jr.writeMapStringBool(4, mediaStatus)
		jr.writeString(5, `{"AddParticipantEnabled":false,"GROUP_COWATCH":false,"MultipleVideoStreamsAllowed":false,"MW_AV_ESCALATION":true,"screen_sharing":false,"sctpSecondPc":false}`)
		jr.writeListStruct(9, 1, func(_ int, dm *compactWriter) {
			dm.writeStruct(1, func(dh *compactWriter) {
				dh.writeString(2, "joining_context")
			})
			dm.writeStruct(3, func(db *compactWriter) {
				db.writeStruct(1, func(gen *compactWriter) {
					gen.writeString(1, "joining_context")
					gen.writeString(2, string(joiningPayload))
				})
			})
		})
		jr.writeStruct(13, func(cms *compactWriter) {
			cms.writeMapStringStructs(1, trackEntries)
		})
		jr.writeStruct(15, func(sp *compactWriter) {
			sp.writeMapStringStates(1, []syncStateEntry{
				{Key: "coplay", Version: 1, Data: []byte{0x32, 0x00}},
				{Key: "E2eeState", Version: 1, Data: e2eeState},
			})
			sp.writeEmptyMap(4)
		})
		jr.writeStruct(17, func(e2ee *compactWriter) {
			e2ee.writeI32(1, 2)
			e2ee.writeBool(2, false)
			e2ee.writeI32(3, 0)
		})
		// Always request SFU media path (1); P2P mode (2) yields empty-SDP JoinResponse on some accounts.
		jr.writeI32(19, 1)
		jr.writeStruct(20, func(es *compactWriter) {
			es.writeI32(1, 0)
		})
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeServerMediaUpdateResponse builds a 200 OK ServerMediaUpdateResponse (#4).
func EncodeServerMediaUpdateResponse(reqHdr RTCHeader, clientSessionID string, seq, version int64) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            1,
		ConferenceName:  reqHdr.ConferenceName,
		TransactionID:   reqHdr.TransactionID,
		ServerInfoData:  reqHdr.ServerInfoData,
		StatusCode:      200,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  reqHdr.ConferenceType,
		Version:         5,
	})
	body := &compactWriter{}
	body.writeStruct(4, func(sub *compactWriter) {
		sub.writeI64(1, version)
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeIceCandidateResponse builds a 200 OK acknowledgment for IceCandidateRequest (#6).
func EncodeIceCandidateResponse(reqHdr RTCHeader, clientSessionID string, seq int64) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            3,
		ConferenceName:  reqHdr.ConferenceName,
		TransactionID:   reqHdr.TransactionID,
		ServerInfoData:  reqHdr.ServerInfoData,
		StatusCode:      200,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  reqHdr.ConferenceType,
		Version:         5,
	})
	body := &compactWriter{}
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeConferenceStateResponse builds a 200 OK ConferenceStateResponse.
func EncodeConferenceStateResponse(reqHdr RTCHeader, clientSessionID string, seq, version int64) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            6,
		ConferenceName:  reqHdr.ConferenceName,
		TransactionID:   reqHdr.TransactionID,
		ServerInfoData:  reqHdr.ServerInfoData,
		StatusCode:      200,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  reqHdr.ConferenceType,
		Version:         5,
	})
	body := &compactWriter{}
	body.writeStruct(12, func(sub *compactWriter) {
		sub.writeI64(1, version)
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeDataMessageResponse builds a 200 OK DataMessageResponse.
func EncodeDataMessageResponse(reqHdr RTCHeader, clientSessionID string, seq int64) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            10,
		ConferenceName:  reqHdr.ConferenceName,
		TransactionID:   reqHdr.TransactionID,
		ServerInfoData:  reqHdr.ServerInfoData,
		StatusCode:      200,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  reqHdr.ConferenceType,
		Version:         5,
	})
	body := &compactWriter{}
	body.writeStruct(19, func(sub *compactWriter) {
		sub.writeEmptyMap(1)
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeNotifyResponse builds a 200 OK NotifyResponse.
func EncodeNotifyResponse(reqHdr RTCHeader, clientSessionID string, seq int64, topic string, version int32) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            21,
		ConferenceName:  reqHdr.ConferenceName,
		TransactionID:   reqHdr.TransactionID,
		ServerInfoData:  reqHdr.ServerInfoData,
		StatusCode:      200,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  reqHdr.ConferenceType,
		Version:         5,
	})
	body := &compactWriter{}
	body.writeStruct(33, func(sub *compactWriter) {
		if topic != "" {
			sub.writeString(2, topic)
		}
		sub.writeI32(3, version)
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeSubscriptionRequest builds a Multiway SubscriptionRequest (#14) to receive SFU media streams.
func EncodeSubscriptionRequest(conferenceName, serverInfoData, txID, clientSessionID, selfUserID string, seq int64) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            8,
		ConferenceName:  conferenceName,
		TransactionID:   txID,
		ServerInfoData:  serverInfoData,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  15,
		Version:         5,
		SenderID:        selfUserID,
	})
	body := &compactWriter{}
	body.writeStruct(14, func(sr *compactWriter) {
		sr.writeListStruct(1, 1, func(_ int, sub *compactWriter) {
			sub.writeString(1, "")
			sub.writeStruct(2, func(opt *compactWriter) {
				opt.writeI32(1, 0)
			})
			sub.writeI32(3, 2)
		})
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

// EncodeE2eeKeyDataMessage builds a DataMessageRequest (#17) carrying an E2eeKey payload.
func EncodeE2eeKeyDataMessage(
	conferenceName, serverInfoData, txID, clientSessionID, selfUserID, recipientUserID string,
	seq int64,
	e2eeKeyPayload []byte,
) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            10,
		ConferenceName:  conferenceName,
		TransactionID:   txID,
		ServerInfoData:  serverInfoData,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  15,
		Version:         5,
		SenderID:        selfUserID,
	})
	body := &compactWriter{}
	body.writeStruct(17, func(dmr *compactWriter) {
		dmr.writeStruct(1, func(dm *compactWriter) {
			dm.writeStruct(1, func(hdr *compactWriter) {
				hdr.writeString(1, selfUserID)
				hdr.writeString(2, "")
				hdr.writeSetString(3, []string{recipientUserID})
				hdr.writeEmptySet(5, ctI32)
			})
			dm.writeStruct(3, func(db *compactWriter) {
				db.writeStruct(1, func(gen *compactWriter) {
					gen.writeString(1, "E2eeKey")
					gen.writeBytes(2, e2eeKeyPayload)
				})
			})
		})
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}

func buildMediaStatusEntries(audioTrackID string, audioEnabled bool, videoTrackID string, videoEnabled bool) (map[string]bool, []struct {
	key string
	fn  func(sub *compactWriter)
}) {
	mediaStatus := make(map[string]bool)
	var trackEntries []struct {
		key string
		fn  func(sub *compactWriter)
	}
	addTrack := func(id string, enabled bool, mediaType int32) {
		if id == "" {
			return
		}
		mediaStatus[id] = enabled
		trackEntries = append(trackEntries, struct {
			key string
			fn  func(sub *compactWriter)
		}{
			key: id,
			fn: func(cti *compactWriter) {
				cti.writeBool(1, enabled)
				cti.writeI32(5, mediaType)
				cti.writeI32(6, 0)
				cti.writeI32(8, 0)
			},
		})
	}
	addTrack(audioTrackID, audioEnabled, 0)
	addTrack(videoTrackID, videoEnabled, 1)
	return mediaStatus, trackEntries
}

// EncodeClientMediaUpdateRequest builds a Multiway ClientMediaUpdateRequest (#15) reporting track on/off state.
func EncodeClientMediaUpdateRequest(
	conferenceName, serverInfoData, txID, clientSessionID, selfUserID string,
	seq, fromVer, toVer int64,
	audioTrackID string,
	audioEnabled bool,
	videoTrackID string,
	videoEnabled bool,
) []byte {
	w := &compactWriter{}
	writeResponseHeader(w, RTCHeader{
		Type:            9,
		ConferenceName:  conferenceName,
		TransactionID:   txID,
		ServerInfoData:  serverInfoData,
		Seq:             seq,
		ClientSessionID: clientSessionID,
		ConferenceType:  15,
		Version:         5,
		SenderID:        selfUserID,
	})
	mediaStatus, trackEntries := buildMediaStatusEntries(audioTrackID, audioEnabled, videoTrackID, videoEnabled)
	body := &compactWriter{}
	body.writeStruct(15, func(sub *compactWriter) {
		sub.writeI64(1, fromVer)
		sub.writeI64(2, toVer)
		sub.writeListStruct(3, 1, func(_ int, cmu *compactWriter) {
			cmu.writeMapStringBool(1, mediaStatus)
			cmu.writeStruct(2, func(cms *compactWriter) {
				cms.writeMapStringStructs(1, trackEntries)
			})
		})
	})
	body.stop()
	w.b = append(w.b, body.b...)
	return EncodeSignalingWrapper(w.b)
}
