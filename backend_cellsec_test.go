package main

import "testing"

// Captured on a device (Android 17 GSI, MediaTek modem, 5G SA) after toggling
// airplane mode. Vendor (RmmNwUrcHdlr) lines must be ignored.
const cellSecSampleLog = `12-03 20:46:30.326  1076  1100 D RmmNwUrcHdlr: [0] handleSecurityAlgorithmsUpdated, connectionEvent[11], encryption[57], integrity[57], isUnprotectedEmergency[0]
12-03 20:46:30.330  2494  2494 D RILJ    : [UNSL]< UNSOL_SECURITY_ALGORITHMS_UPDATED SecurityAlgorithmUpdate{connectionEvent: AS_SIGNALLING_5G, encryption: NEA2, integrity: NEA2, isUnprotectedEmergency: false} [PHONE0]
12-03 20:46:30.331  2494  2494 D NullCipherNotifier: Security algorithm update: subId = 1 SecurityAlgorithmUpdate:{ mConnectionEvent = 11 mEncryption = 57 mIntegrity = 57 mIsUnprotectedEmergency = false mTimestampMillis = 1796291190330}
12-03 20:46:30.381  2494  2494 D RILJ    : [UNSL]< UNSOL_SECURITY_ALGORITHMS_UPDATED SecurityAlgorithmUpdate{connectionEvent: NAS_SIGNALLING_5G, encryption: NEA2, integrity: NEA2, isUnprotectedEmergency: false} [PHONE0]
12-03 20:46:30.382  2494  2494 D NullCipherNotifier: Security algorithm update: subId = 1 SecurityAlgorithmUpdate:{ mConnectionEvent = 10 mEncryption = 57 mIntegrity = 57 mIsUnprotectedEmergency = false mTimestampMillis = 1796291190381}
`

func TestParseCellSecLogRilj(t *testing.T) {
	evs, disc := parseCellSecLog(cellSecSampleLog)
	if len(disc) != 0 {
		t.Fatalf("unexpected disclosures: %+v", disc)
	}
	if len(evs) != 2 {
		t.Fatalf("want 2 events (RILJ only, no NullCipherNotifier duplicates), got %d: %+v", len(evs), evs)
	}
	as, nas := evs[0], evs[1]
	if as.Event != "AS_SIGNALLING_5G" || as.Generation != "5G" || as.Time != "12-03 20:46:30.330" {
		t.Errorf("AS event wrong: %+v", as)
	}
	if nas.Event != "NAS_SIGNALLING_5G" || nas.EventLabel != "5G core signalling (NAS)" {
		t.Errorf("NAS event wrong: %+v", nas)
	}
	if nas.Encryption.Code != "NEA2" || nas.Encryption.Name != "AES-128" || nas.Encryption.Tone != "good" {
		t.Errorf("encryption wrong: %+v", nas.Encryption)
	}
	// HAL reports integrity with the cipher number: NEA2 must become NIA2.
	if nas.Integrity.Code != "NIA2" || nas.Integrity.Name != "AES-CMAC" {
		t.Errorf("integrity wrong: %+v", nas.Integrity)
	}
}

func TestParseCellSecLogNumericFallback(t *testing.T) {
	only := `12-03 20:46:30.382  2494  2494 D NullCipherNotifier: Security algorithm update: subId = 1 SecurityAlgorithmUpdate:{ mConnectionEvent = 10 mEncryption = 55 mIntegrity = 55 mIsUnprotectedEmergency = false mTimestampMillis = 1}`
	evs, _ := parseCellSecLog(only)
	if len(evs) != 1 {
		t.Fatalf("want 1 event, got %d", len(evs))
	}
	e := evs[0]
	if e.Event != "NAS_SIGNALLING_5G" || e.Encryption.Code != "NEA0" || e.Encryption.Tone != "bad" || e.Integrity.Code != "NIA0" {
		t.Errorf("numeric fallback wrong: %+v", e)
	}
}

func TestDecodeCellAlgo(t *testing.T) {
	cases := []struct {
		in        string
		integrity bool
		code      string
		name      string
		tone      string
	}{
		{"NEA0", false, "NEA0", "NULL encryption", "bad"},
		{"NEA1", false, "NEA1", "SNOW 3G", "good"},
		{"NEA2", false, "NEA2", "AES-128", "good"},
		{"NEA3", false, "NEA3", "ZUC-128", "good"},
		{"NEA0", true, "NIA0", "NULL integrity", "bad"},
		{"NEA1", true, "NIA1", "SNOW 3G", "good"},
		{"NEA2", true, "NIA2", "AES-CMAC", "good"},
		{"NEA3", true, "NIA3", "ZUC", "good"},
		{"EEA2", true, "EIA2", "AES-CMAC", "good"},
		{"A51", false, "A51", "A5/1 (broken)", "bad"},
		{"GEA1", true, "GEA1", "none (2G)", "bad"},
		{"UNKNOWN", true, "UNKNOWN", "Unknown", "none"},
	}
	for _, c := range cases {
		got := decodeCellAlgo(c.in, c.integrity)
		if got.Code != c.code || got.Name != c.name || got.Tone != c.tone {
			t.Errorf("decodeCellAlgo(%q,%v) = %+v, want %s/%s/%s", c.in, c.integrity, got, c.code, c.name, c.tone)
		}
	}
}

func TestParseCellDisclosure(t *testing.T) {
	line := `12-03 21:00:00.000  2494  2494 D RILJ    : [UNSL]< UNSOL_CELLULAR_IDENTIFIER_DISCLOSED CellularIdentifierDisclosure:{ mNasProtocolMessage = 7 mIdentifier = 1 mIsEmergency = false [PHONE0]`
	_, disc := parseCellSecLog(line)
	if len(disc) != 1 || disc[0].Identifier != "IMSI" || disc[0].Message != "7" || disc[0].Emergency {
		t.Fatalf("disclosure wrong: %+v", disc)
	}
}

// Shape of dumpsys telephony.registry on the same device, with test PLMN 001/01.
const cellSampleRegistry = `  Phone Id=0
    mServiceState={mVoiceRegState=1(OUT_OF_SERVICE), mDataRegState=0(IN_SERVICE), mChannelNumber=633312, duplexMode()=2, mCellBandwidths=[100000, 20000], mOperatorAlphaLong=TEST NET, mOperatorAlphaShort=TEST, isManualNetworkSelection=false(automatic), getRilVoiceRadioTechnology=0(Unknown), getRilDataRadioTechnology=20(NR_SA), mCssIndicator=unsupported, mIsEmergencyOnly=false, isUsingCarrierAggregation=true, mArfcnRsrpBoost=0, mNetworkRegistrationInfos=[NetworkRegistrationInfo{ domain=PS transportType=WLAN registrationState=UNKNOWN networkRegistrationState=UNKNOWN roamingType=NOT_ROAMING accessNetworkTechnology=UNKNOWN rejectCause=0 emergencyEnabled=false availableServices=[] cellIdentity=null voiceSpecificInfo=null dataSpecificInfo=null nrState=**** rRplmn= isUsingCarrierAggregation=false}, NetworkRegistrationInfo{ domain=PS transportType=WWAN registrationState=HOME networkRegistrationState=HOME roamingType=NOT_ROAMING accessNetworkTechnology=NR rejectCause=0 emergencyEnabled=false availableServices=[DATA,MMS] cellIdentity=CellIdentityNr:{ mPci = [****] mTac = [****] mNrArfcn = [****] mBands = [78] mMcc = 001 mMnc = 01 mNci = [****] mAlphaLong = TEST NET mAlphaShort = TEST mAdditionalPlmns = {} } voiceSpecificInfo=null dataSpecificInfo=android.telephony.DataSpecificRegistrationInfo :{ maxDataCalls = 16 isDcNrRestricted = false isNrAvailable = false isEnDcAvailable = false } nrState=**** rRplmn=00101 isUsingCarrierAggregation=false}], mNrFrequencyRange=0, mIsUsingNonTerrestrialNetwork=false}
    mSignalStrength=SignalStrength:{mCdma=Invalid mGsm=Invalid mWcdma=Invalid mTdscdma=Invalid mLte=Invalid mNr=CellSignalStrengthNr:{ csiRsrp = 2147483647 csiRsrq = 2147483647 csiCqiTableIndex = 2147483647 csiCqiReport = [] ssRsrp = -91 ssRsrq = -11 ssSinr = 12 level = 3 }}
  2026-12-03T19:35:51.079767 - notifyServiceStateForSubscriber: subId=1 phoneId=0 state={mVoiceRegState=1(OUT_OF_SERVICE), mDataRegState=0(IN_SERVICE), getRilDataRadioTechnology=14(LTE)}
`

func TestParseCellConnection(t *testing.T) {
	c := parseCellConnection(cellSampleRegistry)
	if c.Operator != "TEST NET" || c.MCC != "001" || c.MNC != "01" {
		t.Errorf("operator wrong: %+v", c)
	}
	if c.DataRat != "NR_SA" || c.DataRatLabel != "5G Standalone (SA)" || c.ExpectedFamily != "NEA/NIA" || c.AccessTech != "NR" {
		t.Errorf("RAT wrong: %+v", c)
	}
	if len(c.Bands) != 1 || c.Bands[0] != "78" || !c.CarrierAggregation || c.Roaming != "NOT_ROAMING" {
		t.Errorf("cell details wrong: %+v", c)
	}
	if c.DataState != "IN_SERVICE" || c.VoiceState != "OUT_OF_SERVICE" {
		t.Errorf("reg states wrong: %+v", c)
	}
	if c.Signal != "RSRP -91 dBm · RSRQ -11 dB · SINR 12 dB" {
		t.Errorf("signal wrong: %q", c.Signal)
	}
}

func TestParseRadioHalVersion(t *testing.T) {
	m := `    </hal>
    <hal format="aidl">
        <name>android.hardware.radio.network</name>
        <version>5</version>
        <fqname>IRadioNetwork/slot1</fqname>
    </hal>`
	if v := parseRadioHalVersion(m); v != 5 {
		t.Errorf("want 5, got %d", v)
	}
	if v := parseRadioHalVersion("<hal><name>android.hardware.radio.network</name>\n<fqname>IRadioNetwork/slot1</fqname>"); v != 1 {
		t.Errorf("no <version> should be v1, got %d", v)
	}
	if v := parseRadioHalVersion(""); v != 0 {
		t.Errorf("want 0, got %d", v)
	}
}

func TestParseCellSafetyStatus(t *testing.T) {
	d := `	[3] SafetySourceKey{mSourceId='AndroidCellularNetworkSecurity', mUserId=0} -> SafetySourceData{mStatus=SafetySourceStatus{mTitle=Mobile network security, mSummary=Encryption, notifications for unencrypted networks, mSeverityLevel=200, mPendingIntent=PendingIntent{c2dba5b}, mIconAction=null, mEnabled=true}, mIssues=[]}`
	s, sev := parseCellSafetyStatus(d)
	if s != "Encryption, notifications for unencrypted networks" || sev != "info" {
		t.Errorf("got %q / %q", s, sev)
	}
}
