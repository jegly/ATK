package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cellular network security: which encryption / integrity algorithm the phone's
// modem negotiated with the network (5G NEA0-3 / NIA0-3, LTE EEA/EIA, 2G/3G),
// plus the current radio connection.
//
// Android has no public API for the cipher in use. Since Android 15, modems
// with radio HAL IRadioNetwork v3+ send a securityAlgorithmsUpdated indication
// on every (re)connection, which the framework logs to the radio buffer:
//
//   RILJ: [UNSL]< UNSOL_SECURITY_ALGORITHMS_UPDATED SecurityAlgorithmUpdate{connectionEvent: NAS_SIGNALLING_5G, encryption: NEA2, integrity: NEA2, isUnprotectedEmergency: false} [PHONE0]
//   NullCipherNotifier: Security algorithm update: subId = 1 SecurityAlgorithmUpdate:{ mConnectionEvent = 10 mEncryption = 57 mIntegrity = 57 ...}
//
// The modem only sends it while Settings > Security & privacy > Mobile network
// security notifications are on. Read-only: nothing here changes device state
// except CellSecReconnect, which toggles airplane mode to force a fresh report.
//
// Note: the HAL's SecurityAlgorithm enum has no NIA/EIA/UIA values - the
// integrity field reuses the matching cipher number (NEA2 => 128-NIA2), so
// integrity values are translated here.

// CellAlgo is one decoded algorithm.
type CellAlgo struct {
	Code   string `json:"code"`   // e.g. "NEA2" / "NIA2"
	Name   string `json:"name"`   // e.g. "AES-128"
	Detail string `json:"detail"` // one-line explanation
	Tone   string `json:"tone"`   // good | warn | bad | none
}

// CellSecEvent is one security-algorithm report from the modem.
type CellSecEvent struct {
	Time                 string   `json:"time"`
	Event                string   `json:"event"`      // HAL ConnectionEvent, e.g. NAS_SIGNALLING_5G
	EventLabel           string   `json:"eventLabel"` // e.g. "5G core signalling (NAS)"
	Generation           string   `json:"generation"` // 2G | 3G | 4G | 5G | IMS
	Encryption           CellAlgo `json:"encryption"`
	Integrity            CellAlgo `json:"integrity"`
	UnprotectedEmergency bool     `json:"unprotectedEmergency"`
}

// CellDisclosure is a report that the phone sent a permanent identifier
// (IMSI / IMEI) in the clear - what IMSI catchers try to provoke.
type CellDisclosure struct {
	Time       string `json:"time"`
	Identifier string `json:"identifier"`
	Message    string `json:"message"`
	Emergency  bool   `json:"emergency"`
	Raw        string `json:"raw"`
}

// CellConnection is the current radio registration, from dumpsys telephony.registry.
type CellConnection struct {
	Operator           string   `json:"operator"`
	MCC                string   `json:"mcc"`
	MNC                string   `json:"mnc"`
	DataRat            string   `json:"dataRat"`      // RIL name, e.g. NR_SA
	DataRatLabel       string   `json:"dataRatLabel"` // e.g. "5G Standalone (SA)"
	VoiceRat           string   `json:"voiceRat"`
	DataState          string   `json:"dataState"`
	VoiceState         string   `json:"voiceState"`
	AccessTech         string   `json:"accessTech"`
	Bands              []string `json:"bands"`
	CarrierAggregation bool     `json:"carrierAggregation"`
	Roaming            string   `json:"roaming"`
	NrState            string   `json:"nrState"`
	EnDcAvailable      bool     `json:"enDcAvailable"`
	ExpectedFamily     string   `json:"expectedFamily"` // "NEA/NIA" | "EEA/EIA" | ...
	Signal             string   `json:"signal"`         // best-effort summary
}

// CellSecurityReport is everything the Dashboard card and Network Security view show.
type CellSecurityReport struct {
	Connection      CellConnection   `json:"connection"`
	Current         *CellSecEvent    `json:"current"`   // latest core-network (NAS) report
	CurrentAS       *CellSecEvent    `json:"currentAS"` // latest radio (AS) report
	History         []CellSecEvent   `json:"history"`   // newest first
	Disclosures     []CellDisclosure `json:"disclosures"`
	HalVersion      int              `json:"halVersion"` // IRadioNetwork version, 0 = unknown
	Supported       string           `json:"supported"`  // yes | no | unknown
	AndroidStatus   string           `json:"androidStatus"`
	AndroidSeverity string           `json:"androidSeverity"` // info | recommendation | critical | ""
	AirplaneMode    bool             `json:"airplaneMode"`
	Note            string           `json:"note"`
}

// ── algorithm tables ────────────────────────────────────────────────────────

type algoInfo struct{ name, detail, tone string }

var cellCipherInfo = map[string]algoInfo{
	// 5G (TS 33.501)
	"NEA0": {"NULL encryption", "No encryption - traffic can be read over the air", "bad"},
	"NEA1": {"SNOW 3G", "128-NEA1, SNOW 3G stream cipher (128-bit)", "good"},
	"NEA2": {"AES-128", "128-NEA2, AES-128 in counter mode", "good"},
	"NEA3": {"ZUC-128", "128-NEA3, ZUC stream cipher (128-bit)", "good"},
	// LTE (TS 33.401)
	"EEA0": {"NULL encryption", "No encryption - traffic can be read over the air", "bad"},
	"EEA1": {"SNOW 3G", "128-EEA1, SNOW 3G stream cipher (128-bit)", "good"},
	"EEA2": {"AES-128", "128-EEA2, AES-128 in counter mode", "good"},
	"EEA3": {"ZUC-128", "128-EEA3, ZUC stream cipher (128-bit)", "good"},
	// 3G
	"UEA0": {"NULL encryption", "No encryption (3G)", "bad"},
	"UEA1": {"KASUMI", "UEA1, KASUMI block cipher (3G)", "warn"},
	"UEA2": {"SNOW 3G", "UEA2, SNOW 3G (3G)", "warn"},
	// 2G data
	"GEA0": {"NULL encryption", "No encryption (2G data)", "bad"},
	"GEA1": {"GEA/1 (broken)", "Practically broken - effectively no protection", "bad"},
	"GEA2": {"GEA/2 (weak)", "Weak 2G cipher", "bad"},
	"GEA3": {"KASUMI 64-bit", "2G data, KASUMI with 64-bit key", "warn"},
	"GEA4": {"KASUMI 128-bit", "2G data, KASUMI with 128-bit key", "warn"},
	"GEA5": {"SNOW 3G", "2G data, SNOW 3G based", "warn"},
	// 2G voice
	"A50": {"A5/0 (NULL)", "No encryption (2G voice)", "bad"},
	"A51": {"A5/1 (broken)", "Broken 2G cipher - can be cracked in real time", "bad"},
	"A52": {"A5/2 (broken)", "Broken, export-grade 2G cipher", "bad"},
	"A53": {"A5/3 KASUMI", "2G voice, KASUMI with 64-bit key", "warn"},
	"A54": {"A5/4 KASUMI", "2G voice, KASUMI with 128-bit key", "warn"},
}

var cellIntegrityInfo = map[string]algoInfo{
	"NIA0": {"NULL integrity", "No integrity protection - signalling can be tampered with (only allowed for emergency calls)", "bad"},
	"NIA1": {"SNOW 3G", "128-NIA1, SNOW 3G based MAC", "good"},
	"NIA2": {"AES-CMAC", "128-NIA2, AES-128 CMAC", "good"},
	"NIA3": {"ZUC", "128-NIA3, ZUC based MAC", "good"},
	"EIA0": {"NULL integrity", "No integrity protection - signalling can be tampered with (only allowed for emergency calls)", "bad"},
	"EIA1": {"SNOW 3G", "128-EIA1, SNOW 3G based MAC", "good"},
	"EIA2": {"AES-CMAC", "128-EIA2, AES-128 CMAC", "good"},
	"EIA3": {"ZUC", "128-EIA3, ZUC based MAC", "good"},
	"UIA0": {"NULL integrity", "No integrity protection (3G)", "bad"},
	"UIA1": {"KASUMI", "UIA1, KASUMI based MAC (3G)", "warn"},
	"UIA2": {"SNOW 3G", "UIA2, SNOW 3G based MAC (3G)", "warn"},
}

// HAL SecurityAlgorithm enum values, for the NullCipherNotifier fallback which
// logs numbers. Only the radio-access algorithms are mapped; anything else is
// shown as "#<n>".
var cellAlgoByNum = map[int]string{
	0: "A50", 1: "A51", 2: "A52", 3: "A53", 4: "A54",
	14: "GEA0", 15: "GEA1", 16: "GEA2", 17: "GEA3", 18: "GEA4", 19: "GEA5",
	29: "UEA0", 30: "UEA1", 31: "UEA2",
	41: "EEA0", 42: "EEA1", 43: "EEA2", 44: "EEA3",
	55: "NEA0", 56: "NEA1", 57: "NEA2", 58: "NEA3",
	113: "UNKNOWN", 114: "OTHER",
}

// HAL ConnectionEvent enum.
var cellEventByNum = map[int]string{
	0: "CS_SIGNALLING_GSM", 1: "PS_SIGNALLING_GPRS", 2: "CS_SIGNALLING_3G", 3: "PS_SIGNALLING_3G",
	4: "NAS_SIGNALLING_LTE", 5: "AS_SIGNALLING_LTE",
	6: "VOLTE_SIP", 7: "VOLTE_SIP_SOS", 8: "VOLTE_RTP", 9: "VOLTE_RTP_SOS",
	10: "NAS_SIGNALLING_5G", 11: "AS_SIGNALLING_5G",
	12: "VONR_SIP", 13: "VONR_SIP_SOS", 14: "VONR_RTP", 15: "VONR_RTP_SOS",
}

var cellEventLabels = map[string][2]string{ // label, generation
	"CS_SIGNALLING_GSM":  {"2G voice signalling", "2G"},
	"PS_SIGNALLING_GPRS": {"2G data (GPRS)", "2G"},
	"CS_SIGNALLING_3G":   {"3G voice signalling", "3G"},
	"PS_SIGNALLING_3G":   {"3G data signalling", "3G"},
	"NAS_SIGNALLING_LTE": {"4G core signalling (NAS)", "4G"},
	"AS_SIGNALLING_LTE":  {"4G radio link (AS)", "4G"},
	"VOLTE_SIP":          {"VoLTE call setup (SIP)", "IMS"},
	"VOLTE_SIP_SOS":      {"VoLTE emergency call setup", "IMS"},
	"VOLTE_RTP":          {"VoLTE call audio (RTP)", "IMS"},
	"VOLTE_RTP_SOS":      {"VoLTE emergency call audio", "IMS"},
	"NAS_SIGNALLING_5G":  {"5G core signalling (NAS)", "5G"},
	"AS_SIGNALLING_5G":   {"5G radio link (AS)", "5G"},
	"VONR_SIP":           {"VoNR call setup (SIP)", "IMS"},
	"VONR_SIP_SOS":       {"VoNR emergency call setup", "IMS"},
	"VONR_RTP":           {"VoNR call audio (RTP)", "IMS"},
	"VONR_RTP_SOS":       {"VoNR emergency call audio", "IMS"},
}

// decodeCellAlgo turns a HAL algorithm name into a CellAlgo. For the integrity
// field the HAL reuses cipher names, so NEAx/EEAx/UEAx become NIAx/EIAx/UIAx.
func decodeCellAlgo(code string, integrity bool) CellAlgo {
	code = strings.ToUpper(strings.TrimSpace(code))
	if integrity && len(code) == 4 && strings.HasSuffix(code[:3], "EA") {
		switch code[0] {
		case 'N', 'E', 'U':
			code = code[:1] + "IA" + code[3:]
		}
	}
	table := cellCipherInfo
	if integrity {
		table = cellIntegrityInfo
	}
	if info, ok := table[code]; ok {
		return CellAlgo{Code: code, Name: info.name, Detail: info.detail, Tone: info.tone}
	}
	if integrity {
		// 2G algorithms have no separate integrity protection.
		if info, ok := cellCipherInfo[code]; ok && (strings.HasPrefix(code, "GEA") || strings.HasPrefix(code, "A5")) {
			return CellAlgo{Code: code, Name: "none (2G)", Detail: "2G has no integrity protection; reported cipher: " + info.name, Tone: "bad"}
		}
	}
	switch code {
	case "", "UNKNOWN":
		return CellAlgo{Code: "UNKNOWN", Name: "Unknown", Detail: "The modem did not report this algorithm", Tone: "none"}
	case "OTHER":
		return CellAlgo{Code: "OTHER", Name: "Other", Detail: "An algorithm outside the Android list", Tone: "none"}
	}
	return CellAlgo{Code: code, Name: code, Detail: "", Tone: "none"}
}

func cellEvent(time, event, enc, integ string, sos bool) CellSecEvent {
	ev := CellSecEvent{
		Time:                 time,
		Event:                event,
		Encryption:           decodeCellAlgo(enc, false),
		Integrity:            decodeCellAlgo(integ, true),
		UnprotectedEmergency: sos,
	}
	if l, ok := cellEventLabels[event]; ok {
		ev.EventLabel, ev.Generation = l[0], l[1]
	} else {
		ev.EventLabel = event
	}
	return ev
}

// ── log parsing ─────────────────────────────────────────────────────────────

var (
	cellLogTimeRe = regexp.MustCompile(`^(\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3})`)
	// RILJ form: names.
	cellRiljRe = regexp.MustCompile(`UNSOL_SECURITY_ALGORITHMS_UPDATED.*?connectionEvent:\s*(\w+),\s*encryption:\s*(\w+),\s*integrity:\s*(\w+)(?:,\s*isUnprotectedEmergency:\s*(\w+))?`)
	// NullCipherNotifier form: numbers.
	cellNcnRe = regexp.MustCompile(`Security algorithm update:.*?mConnectionEvent\s*=\s*(\d+)\s+mEncryption\s*=\s*(\d+)\s+mIntegrity\s*=\s*(\d+)(?:\s+mIsUnprotectedEmergency\s*=\s*(\w+))?`)
	cellKVRe  = regexp.MustCompile(`m?([A-Za-z]+)\s*[:=]\s*([A-Za-z0-9_]+)`)
)

var cellIdentifierNames = map[string]string{"0": "UNKNOWN", "1": "IMSI", "2": "IMEI", "3": "SUCI"}

// parseCellSecLog extracts algorithm reports and identifier disclosures from
// logcat (threadtime) text, oldest first. RILJ lines are preferred; the
// NullCipherNotifier numeric lines are only used when no RILJ lines exist, so
// the same report isn't counted twice.
func parseCellSecLog(text string) ([]CellSecEvent, []CellDisclosure) {
	var rilj, ncn []CellSecEvent
	var disc []CellDisclosure
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		ts := ""
		if m := cellLogTimeRe.FindStringSubmatch(line); m != nil {
			ts = m[1]
		}
		if m := cellRiljRe.FindStringSubmatch(line); m != nil {
			rilj = append(rilj, cellEvent(ts, strings.ToUpper(m[1]), m[2], m[3], strings.EqualFold(m[4], "true")))
			continue
		}
		if m := cellNcnRe.FindStringSubmatch(line); m != nil {
			evN, _ := strconv.Atoi(m[1])
			encN, _ := strconv.Atoi(m[2])
			intN, _ := strconv.Atoi(m[3])
			ev, ok := cellEventByNum[evN]
			if !ok {
				ev = fmt.Sprintf("EVENT_%d", evN)
			}
			enc, ok := cellAlgoByNum[encN]
			if !ok {
				enc = fmt.Sprintf("#%d", encN)
			}
			in, ok := cellAlgoByNum[intN]
			if !ok {
				in = fmt.Sprintf("#%d", intN)
			}
			ncn = append(ncn, cellEvent(ts, ev, enc, in, strings.EqualFold(m[4], "true")))
			continue
		}
		if strings.Contains(line, "UNSOL_CELLULAR_IDENTIFIER_DISCLOSED") {
			d := CellDisclosure{Time: ts, Raw: line}
			for _, kv := range cellKVRe.FindAllStringSubmatch(line, -1) {
				k := strings.ToLower(kv[1])
				switch {
				case k == "identifier":
					d.Identifier = kv[2]
					if n, ok := cellIdentifierNames[kv[2]]; ok {
						d.Identifier = n
					}
				case strings.Contains(k, "protocolmessage"):
					d.Message = kv[2]
				case k == "isemergency":
					d.Emergency = strings.EqualFold(kv[2], "true")
				}
			}
			disc = append(disc, d)
		}
	}
	if len(rilj) > 0 {
		return rilj, disc
	}
	return ncn, disc
}

// ── connection parsing ──────────────────────────────────────────────────────

var (
	cellOperatorRe  = regexp.MustCompile(`mOperatorAlphaLong=([^,]*)`)
	cellDataRatRe   = regexp.MustCompile(`getRilDataRadioTechnology=\d+\(([^)]*)\)`)
	cellVoiceRatRe  = regexp.MustCompile(`getRilVoiceRadioTechnology=\d+\(([^)]*)\)`)
	cellDataRegRe   = regexp.MustCompile(`mDataRegState=\d+\(([^)]*)\)`)
	cellVoiceRegRe  = regexp.MustCompile(`mVoiceRegState=\d+\(([^)]*)\)`)
	cellAccessRe    = regexp.MustCompile(`accessNetworkTechnology=(\w+)`)
	cellBandsRe     = regexp.MustCompile(`mBands = \[([^\]]*)\]`)
	cellMccRe       = regexp.MustCompile(`mMcc = (\d+)`)
	cellMncRe       = regexp.MustCompile(`mMnc = (\d+)`)
	cellNrStateRe   = regexp.MustCompile(`nrState=(\S+)`)
	cellEnDcRe      = regexp.MustCompile(`isEnDcAvailable = (true|false)`)
	cellRoamingRe   = regexp.MustCompile(`roamingType=(\w+)`)
	cellSignalNrRe  = regexp.MustCompile(`ssRsrp = (-?\d+)\s+ssRsrq = (-?\d+)\s+ssSinr = (-?\d+)`)
	cellSignalLteRe = regexp.MustCompile(`rsrp=(-?\d+)\s+rsrq=(-?\d+)\s+rssnr=(-?\d+)`)
)

func firstSub(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil && len(m) > 1 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// parseCellConnection reads the current-state lines of dumpsys
// telephony.registry. With several SIMs it prefers the one with data in service.
func parseCellConnection(dump string) CellConnection {
	var states []string
	var signal string
	for _, line := range strings.Split(dump, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "mServiceState="):
			states = append(states, t)
		case strings.HasPrefix(t, "mSignalStrength=") && signal == "":
			signal = t
		}
	}
	var st string
	for _, s := range states {
		if strings.Contains(s, "mDataRegState=0(IN_SERVICE)") {
			st = s
			break
		}
	}
	if st == "" && len(states) > 0 {
		st = states[0]
	}

	c := CellConnection{Bands: []string{}}
	if st == "" {
		return c
	}
	c.Operator = firstSub(cellOperatorRe, st)
	c.DataRat = firstSub(cellDataRatRe, st)
	c.VoiceRat = firstSub(cellVoiceRatRe, st)
	c.DataState = firstSub(cellDataRegRe, st)
	c.VoiceState = firstSub(cellVoiceRegRe, st)
	// Top-level flag only (each registration info has its own, usually false).
	c.CarrierAggregation = strings.Contains(strings.SplitN(st, "mNetworkRegistrationInfos", 2)[0], "isUsingCarrierAggregation=true")

	// The cellular data registration (PS over WWAN) holds the cell details.
	for _, nri := range strings.Split(st, "NetworkRegistrationInfo{") {
		if !strings.Contains(nri, "domain=PS transportType=WWAN") {
			continue
		}
		c.AccessTech = firstSub(cellAccessRe, nri)
		if b := firstSub(cellBandsRe, nri); b != "" {
			for _, x := range strings.Split(b, ",") {
				if x = strings.TrimSpace(x); x != "" {
					c.Bands = append(c.Bands, x)
				}
			}
		}
		c.MCC = firstSub(cellMccRe, nri)
		c.MNC = firstSub(cellMncRe, nri)
		c.NrState = firstSub(cellNrStateRe, nri)
		c.EnDcAvailable = firstSub(cellEnDcRe, nri) == "true"
		c.Roaming = firstSub(cellRoamingRe, nri)
		break
	}

	nr := c.AccessTech == "NR" || c.DataRat == "NR_SA" || c.DataRat == "NR"
	switch {
	case c.DataRat == "NR_SA" || (c.AccessTech == "NR" && c.DataRat != "LTE" && c.DataRat != "LTE_CA"):
		c.DataRatLabel = "5G Standalone (SA)"
		c.ExpectedFamily = "NEA/NIA"
	case (c.DataRat == "LTE" || c.DataRat == "LTE_CA") && (c.NrState == "CONNECTED"):
		c.DataRatLabel = "5G Non-Standalone (NSA, LTE anchor)"
		c.ExpectedFamily = "EEA/EIA"
	case c.DataRat == "LTE" || c.DataRat == "LTE_CA":
		c.DataRatLabel = "4G LTE"
		c.ExpectedFamily = "EEA/EIA"
	case c.DataRat == "IWLAN":
		c.DataRatLabel = "Wi-Fi calling (IWLAN)"
		c.ExpectedFamily = "IPsec (not radio)"
	case c.DataRat == "UMTS" || c.DataRat == "HSPA" || c.DataRat == "HSPAP" || c.DataRat == "HSDPA" || c.DataRat == "HSUPA" || c.DataRat == "TD_SCDMA":
		c.DataRatLabel = "3G"
		c.ExpectedFamily = "UEA/UIA"
	case c.DataRat == "GPRS" || c.DataRat == "EDGE" || c.DataRat == "GSM":
		c.DataRatLabel = "2G"
		c.ExpectedFamily = "A5 / GEA (weak)"
	case c.DataRat == "" || c.DataRat == "Unknown":
		c.DataRatLabel = "No mobile data"
	default:
		c.DataRatLabel = c.DataRat
	}

	if signal != "" {
		if m := cellSignalNrRe.FindStringSubmatch(signal); nr && m != nil && m[1] != "2147483647" {
			c.Signal = fmt.Sprintf("RSRP %s dBm · RSRQ %s dB · SINR %s dB", m[1], m[2], m[3])
		} else if m := cellSignalLteRe.FindStringSubmatch(signal); m != nil && m[1] != "2147483647" {
			c.Signal = fmt.Sprintf("RSRP %s dBm · RSRQ %s dB · SNR %s", m[1], m[2], m[3])
		}
	}
	return c
}

var cellHalRe = regexp.MustCompile(`(?s)<name>android\.hardware\.radio\.network</name>\s*(?:<version>(\d+)</version>)?`)

// parseRadioHalVersion returns the highest IRadioNetwork AIDL version in the
// vendor VINTF manifest (an AIDL HAL with no <version> is v1), or 0 if absent.
func parseRadioHalVersion(manifest string) int {
	best := 0
	for _, m := range cellHalRe.FindAllStringSubmatch(manifest, -1) {
		v := 1
		if m[1] != "" {
			v, _ = strconv.Atoi(m[1])
		}
		if v > best {
			best = v
		}
	}
	return best
}

// The summary text can itself contain commas, so match up to ", mSeverityLevel=".
var cellSafetyRe = regexp.MustCompile(`mSourceId='AndroidCellularNetworkSecurity'[^\n]*?-> SafetySourceData\{mStatus=SafetySourceStatus\{[^\n]*?mSummary=([^\n]*?), mSeverityLevel=(\d+)`)

func parseCellSafetyStatus(dump string) (summary, severity string) {
	m := cellSafetyRe.FindStringSubmatch(dump)
	if m == nil {
		return "", ""
	}
	switch m[2] {
	case "100", "200":
		severity = "info"
	case "300":
		severity = "recommendation"
	case "400":
		severity = "critical"
	}
	return strings.TrimSpace(m[1]), severity
}

// ── Wails-bound methods ─────────────────────────────────────────────────────

// GetCellSecurity reads the current cellular connection and the most recent
// cipher/integrity reports from the radio log. Read-only.
func (a *App) GetCellSecurity() (CellSecurityReport, error) {
	r := CellSecurityReport{History: []CellSecEvent{}, Disclosures: []CellDisclosure{}, Supported: "unknown"}
	var (
		wg                    sync.WaitGroup
		regOut, logOut, vintf string
		safety, airplane      string
		regErr                error
	)
	wg.Add(5)
	// All fixed commands; output is filtered here in Go rather than piped on-device.
	go func() {
		defer wg.Done()
		regOut, regErr = a.runAdbShellTimeout(20*time.Second, "dumpsys", "telephony.registry")
	}()
	go func() {
		defer wg.Done()
		logOut, _ = a.runAdbShellTimeout(20*time.Second, "logcat", "-d", "-b", "radio", "-v", "threadtime", "-s", "RILJ:D", "NullCipherNotifier:D")
	}()
	go func() {
		defer wg.Done()
		// The glob expands on-device; "; true" keeps a missing fragment dir from failing the read.
		vintf, _ = a.runAdbShellTimeout(10*time.Second, "cat", "/vendor/etc/vintf/manifest.xml", "/vendor/etc/vintf/manifest/*.xml", "2>/dev/null", ";", "true")
	}()
	go func() {
		defer wg.Done()
		safety, _ = a.runAdbShellTimeout(20*time.Second, "dumpsys", "safety_center")
	}()
	go func() {
		defer wg.Done()
		airplane, _ = a.runAdbShell("settings", "get", "global", "airplane_mode_on")
	}()
	wg.Wait()
	if regErr != nil {
		return r, regErr
	}

	r.Connection = parseCellConnection(regOut)
	r.AirplaneMode = strings.TrimSpace(airplane) == "1"
	r.HalVersion = parseRadioHalVersion(vintf)
	r.AndroidStatus, r.AndroidSeverity = parseCellSafetyStatus(safety)

	events, disc := parseCellSecLog(logOut)
	for i := len(events) - 1; i >= 0; i-- { // newest first
		r.History = append(r.History, events[i])
	}
	for i := len(disc) - 1; i >= 0; i-- {
		r.Disclosures = append(r.Disclosures, disc[i])
	}
	for i := range r.History {
		ev := &r.History[i]
		isNAS := strings.HasPrefix(ev.Event, "NAS_") || strings.HasPrefix(ev.Event, "CS_") || strings.HasPrefix(ev.Event, "PS_")
		if isNAS && r.Current == nil {
			r.Current = ev
		}
		if strings.HasPrefix(ev.Event, "AS_") && r.CurrentAS == nil {
			r.CurrentAS = ev
		}
	}
	if r.Current == nil && len(r.History) > 0 {
		r.Current = &r.History[0]
	}

	switch {
	case len(r.History) > 0:
		r.Supported = "yes"
	case r.HalVersion >= 3:
		r.Supported = "yes"
		r.Note = "No cipher report in the radio log yet. Make sure Mobile network security notifications are on, then press Re-check (briefly reconnects mobile data)."
	case r.HalVersion > 0:
		r.Supported = "no"
		r.Note = fmt.Sprintf("This phone's modem interface (IRadioNetwork v%d) is too old to report the cipher - v3 or newer is needed (Android 15+ with a supporting modem).", r.HalVersion)
	default:
		r.Note = "No cipher report found. This needs Android 15+ with a modem that supports cipher reporting, and Mobile network security notifications turned on."
	}
	return r, nil
}

// CellSecReconnect forces the modem to re-register (airplane mode on, then off)
// so it emits fresh cipher reports. Interrupts calls and mobile data for ~10s.
// Refuses if airplane mode is already on, so it never leaves the radio off.
func (a *App) CellSecReconnect() error {
	cur, err := a.runAdbShell("settings", "get", "global", "airplane_mode_on")
	if err != nil {
		return err
	}
	if strings.TrimSpace(cur) == "1" {
		return fmt.Errorf("airplane mode is already on - turn it off on the phone first")
	}
	if _, err := a.runAdbShell("cmd", "connectivity", "airplane-mode", "enable"); err != nil {
		return fmt.Errorf("could not toggle airplane mode: %w", err)
	}
	time.Sleep(6 * time.Second)
	var lastErr error
	for i := 0; i < 3; i++ { // always try hard to turn the radio back on
		if _, lastErr = a.runAdbShell("cmd", "connectivity", "airplane-mode", "disable"); lastErr == nil {
			return nil
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("airplane mode may still be ON - turn it off on the phone: %w", lastErr)
}

// OpenCellSecuritySettings opens Settings > Mobile network security on the phone.
func (a *App) OpenCellSecuritySettings() error {
	_, err := a.runAdbShell("am", "start", "-a", "android.settings.CELLULAR_NETWORK_SECURITY")
	return err
}
