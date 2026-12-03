import { useState, useEffect, useCallback, useRef } from 'react'
import { RefreshCw, RadioTower, Lock, ShieldCheck, ShieldAlert, Settings2, RotateCw, AlertTriangle, Info } from 'lucide-react'
import { GetCellSecurity, CellSecReconnect, OpenCellSecuritySettings } from '../../lib/wails'
import { notify } from '../../lib/notify'
import { NR_CIPHERS, NR_INTEGRITY, toneText, toneBadge, worstTone, plmn, bandsLabel, staleHint, type AlgoRef } from '../../lib/cellsec'
import type { CellSecurityReport, CellAlgo, CellSecEvent } from '../../lib/types'

export default function ViewNetSecurity() {
  const [report, setReport] = useState<CellSecurityReport | null>(null)
  const [loading, setLoading] = useState(false)
  const [rechecking, setRechecking] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const cancelled = useRef(false)

  const load = useCallback(async (quiet = false) => {
    setLoading(true)
    try {
      const r = await GetCellSecurity()
      setReport(r)
      return r
    } catch (e: any) {
      if (!quiet) notify.error(e)
      return null
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    cancelled.current = false
    load()
    return () => { cancelled.current = true }
  }, [load])

  // Airplane mode on/off forces a fresh registration, which makes the modem
  // send new cipher reports. Then poll until a newer report shows up.
  const recheck = async () => {
    setConfirming(false)
    setRechecking(true)
    const before = report?.history?.[0]?.time ?? ''
    const id = notify.loading('Reconnecting mobile network...')
    try {
      await CellSecReconnect()
      notify.dismiss(id)
      const waitId = notify.loading('Waiting for the modem to report its cipher...')
      let got = false
      for (let i = 0; i < 15 && !cancelled.current; i++) {
        await new Promise(res => setTimeout(res, 3000))
        const r = await load(true)
        if (r?.history?.[0] && r.history[0].time !== before) { got = true; break }
      }
      notify.dismiss(waitId)
      if (got) notify.success('Got a fresh cipher report')
      else notify.error('No new report within 45s. Check Mobile network security notifications are on.')
    } catch (e: any) {
      notify.dismiss(id)
      notify.error(e)
    } finally {
      setRechecking(false)
    }
  }

  const openSettings = async () => {
    try { await OpenCellSecuritySettings(); notify.success('Opened on the phone') }
    catch (e: any) { notify.error(e) }
  }

  const c = report?.connection
  const cur = report?.current
  const overall = cur ? worstTone(cur.encryption.tone, cur.integrity.tone) : 'none'

  return (
    <div className="p-4 space-y-4 h-full overflow-auto">
      {/* Header */}
      <div className="flex items-center gap-2 flex-wrap">
        <RadioTower size={16} className="text-accent-green" />
        <h1 className="text-base font-medium text-text-primary">Network Security</h1>
        <span className="text-[11px] text-text-muted">mobile network encryption &amp; integrity</span>
        <div className="ml-auto flex items-center gap-2">
          <button onClick={openSettings} className="btn-ghost text-xs" title="Settings > Security & privacy > Mobile network security">
            <Settings2 size={13} /> Phone settings
          </button>
          {confirming ? (
            <span className="flex items-center gap-1.5 text-xs">
              <span className="text-warn">Drops calls &amp; mobile data ~10s.</span>
              <button onClick={recheck} className="btn-warn text-xs">Reconnect</button>
              <button onClick={() => setConfirming(false)} className="btn-ghost text-xs">Cancel</button>
            </span>
          ) : (
            <button onClick={() => setConfirming(true)} disabled={rechecking || loading || report?.airplaneMode} className="btn-ghost text-xs"
              title="Briefly toggles airplane mode so the modem reports its cipher again">
              <RotateCw size={13} className={rechecking ? 'animate-spin' : ''} /> Re-check
            </button>
          )}
          <button onClick={() => load()} disabled={loading} className="btn-ghost text-xs">
            <RefreshCw size={13} className={loading ? 'animate-spin' : ''} /> Refresh
          </button>
        </div>
      </div>

      {!report && loading && (
        <div className="flex items-center justify-center h-32">
          <div className="w-5 h-5 border-2 border-accent-green border-t-transparent rounded-full animate-spin" />
        </div>
      )}
      {!report && !loading && (
        <div className="card p-6 text-center text-text-muted text-sm">Connect a device and click Refresh</div>
      )}

      {report && (
        <>
          {report.airplaneMode && (
            <Banner tone="warn">Airplane mode is on, so there is no mobile connection.</Banner>
          )}
          {report.note && <Banner tone={report.supported === 'no' ? 'bad' : 'warn'}>{report.note}</Banner>}
          {staleHint(report) && <Banner tone="warn">{staleHint(report)}</Banner>}

          {/* Current algorithms */}
          {cur && (
            <div className="card p-4 space-y-3">
              <div className="flex items-center gap-2">
                {overall === 'bad'
                  ? <ShieldAlert size={14} className="text-danger" />
                  : <ShieldCheck size={14} className="text-accent-green" />}
                <p className="section-title">In use now</p>
                <span className="text-[11px] text-text-muted">
                  {cur.eventLabel}{cur.time ? ` · reported ${cur.time}` : ''}
                </span>
                {cur.unprotectedEmergency && <span className="badge-yellow text-[11px]">unprotected emergency session</span>}
              </div>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                <AlgoTile label="Encryption" algo={cur.encryption} />
                <AlgoTile label="Integrity" algo={cur.integrity} />
              </div>
              {report.currentAS && !sameAlgos(report.currentAS, cur) && (
                <p className="text-xs text-text-secondary">
                  Radio link ({report.currentAS.eventLabel}):{' '}
                  <span className={toneText[report.currentAS.encryption.tone]}>{report.currentAS.encryption.code} · {report.currentAS.encryption.name}</span>
                  {' / '}
                  <span className={toneText[report.currentAS.integrity.tone]}>{report.currentAS.integrity.code} · {report.currentAS.integrity.name}</span>
                </p>
              )}
              {report.currentAS && sameAlgos(report.currentAS, cur) && (
                <p className="text-[11px] text-text-muted">Core network (NAS) and radio link (AS) use the same algorithms.</p>
              )}
            </div>
          )}

          <div className="grid grid-cols-1 xl:grid-cols-2 gap-4">
            {/* Connection */}
            <div className="card p-4 space-y-3">
              <div className="flex items-center gap-2">
                <RadioTower size={14} className="text-accent-green" />
                <p className="section-title">Current connection</p>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-x-6 gap-y-2">
                <Row label="Network" value={c?.dataRatLabel} />
                <Row label="Operator" value={c?.operator} />
                <Row label="MCC-MNC" value={c ? plmn(c.mcc, c.mnc) : ''} mono />
                <Row label="Bands" value={c ? bandsLabel(c.bands, c.accessTech) : ''} mono />
                <Row label="Carrier aggr." value={c ? (c.carrierAggregation ? 'Yes' : 'No') : ''} />
                <Row label="Data" value={c?.dataState} />
                <Row label="Voice (CS)" value={c?.voiceState} />
                <Row label="Roaming" value={c?.roaming?.replace(/_/g, ' ').toLowerCase()} />
                <Row label="Signal" value={c?.signal} />
                <Row label="Applies" value={c?.expectedFamily} />
                <Row label="Modem iface" value={report.halVersion ? `IRadioNetwork v${report.halVersion}${report.halVersion >= 3 ? ' (reports cipher)' : ' (too old)'}` : 'unknown'} />
                <Row label="Android" value={report.androidStatus} />
              </div>
              {c?.dataRat && c.dataRat !== 'NR_SA' && c.expectedFamily === 'EEA/EIA' && (
                <p className="text-[11px] text-text-muted flex gap-1.5">
                  <Info size={12} className="shrink-0 mt-0.5" />
                  On 4G / 5G non-standalone the control channel is LTE, so the LTE algorithms (EEA/EIA) apply instead of NEA/NIA. They use the same ciphers.
                </p>
              )}
            </div>

            {/* Identifier disclosures */}
            <div className="card p-4 space-y-3">
              <div className="flex items-center gap-2">
                <Lock size={14} className="text-accent-green" />
                <p className="section-title">Identifier exposure</p>
              </div>
              <p className="text-[11px] text-text-muted">
                Times the phone sent its permanent ID (IMSI/IMEI) unencrypted. Fake base stations (IMSI catchers) try to trigger this.
              </p>
              {report.disclosures.length === 0 ? (
                <p className="text-xs text-accent-green">None in the radio log.</p>
              ) : (
                <div className="space-y-1">
                  {report.disclosures.map((d, i) => (
                    <div key={i} className="flex items-center gap-2 text-xs" title={d.raw}>
                      <span className="mono text-text-muted w-36 shrink-0">{d.time}</span>
                      <span className="badge-red">{d.identifier || 'identifier'}</span>
                      <span className="text-text-secondary truncate">{d.message ? `NAS msg ${d.message}` : ''}{d.emergency ? ' · emergency' : ''}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>

          {/* Reference tables */}
          <div className="grid grid-cols-1 xl:grid-cols-2 gap-4">
            <RefTable title="5G encryption identifiers" rows={NR_CIPHERS} active={[cur?.encryption.code, report.currentAS?.encryption.code]} />
            <RefTable title="5G integrity identifiers" rows={NR_INTEGRITY} active={[cur?.integrity.code, report.currentAS?.integrity.code]} />
          </div>

          {/* History */}
          <div className="card p-4 space-y-3">
            <p className="section-title">Report history <span className="text-text-muted font-normal">({report.history.length} in radio log)</span></p>
            {report.history.length === 0 ? (
              <p className="text-xs text-text-muted">No reports yet.</p>
            ) : (
              <div className="overflow-auto max-h-72">
                <table className="w-full text-xs">
                  <thead className="text-text-muted text-left">
                    <tr><th className="font-normal py-1 pr-4">Time</th><th className="font-normal pr-4">Layer</th><th className="font-normal pr-4">Encryption</th><th className="font-normal">Integrity</th></tr>
                  </thead>
                  <tbody>
                    {report.history.map((h, i) => (
                      <tr key={i} className="border-t border-bg-border/40">
                        <td className="mono text-text-muted py-1 pr-4 whitespace-nowrap">{h.time}</td>
                        <td className="text-text-secondary pr-4 whitespace-nowrap">{h.eventLabel}</td>
                        <td className={`pr-4 whitespace-nowrap ${toneText[h.encryption.tone]}`}>{h.encryption.code} · {h.encryption.name}</td>
                        <td className={`whitespace-nowrap ${toneText[h.integrity.tone]}`}>{h.integrity.code} · {h.integrity.name}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          <p className="text-[11px] text-text-muted">
            The network picks the algorithm; the phone can't choose. Source: the modem's security-algorithm reports (Android 15+, radio HAL v3+),
            which need Mobile network security notifications switched on.
          </p>
        </>
      )}
    </div>
  )
}

function sameAlgos(a: CellSecEvent, b: CellSecEvent) {
  return a.encryption.code === b.encryption.code && a.integrity.code === b.integrity.code
}

function AlgoTile({ label, algo }: { label: string; algo: CellAlgo }) {
  return (
    <div className={`rounded-sm bg-bg-raised px-3 py-2.5 border ${algo.tone === 'bad' ? 'border-danger/40' : 'border-bg-border'}`}>
      <p className="text-[11px] text-text-muted">{label}</p>
      <p className={`text-lg font-medium ${toneText[algo.tone]}`}>
        <span className="mono">{algo.code}</span> <span className="text-text-muted">·</span> {algo.name}
      </p>
      {algo.detail && <p className="text-xs text-text-secondary mt-0.5">{algo.detail}</p>}
    </div>
  )
}

function RefTable({ title, rows, active }: { title: string; rows: AlgoRef[]; active: (string | undefined)[] }) {
  return (
    <div className="card p-4 space-y-2">
      <p className="section-title">{title}</p>
      <div className="space-y-1">
        {rows.map(r => {
          const inUse = active.includes(r.code)
          return (
            <div key={r.code} className={`flex items-start gap-3 rounded-sm px-2 py-1.5 ${inUse ? 'bg-accent-green/10 ring-1 ring-accent-green/40' : ''}`}>
              <span className={`mono text-xs w-12 shrink-0 pt-0.5 ${toneText[r.tone]}`}>{r.code}</span>
              <span className="text-xs text-text-primary w-28 shrink-0 pt-0.5">{r.name}</span>
              <span className="text-xs text-text-secondary flex-1">{r.meaning}</span>
              {inUse && <span className={`${toneBadge.good} text-[10px] shrink-0`}>in use</span>}
            </div>
          )
        })}
      </div>
    </div>
  )
}

function Row({ label, value, mono }: { label: string; value?: string; mono?: boolean }) {
  return (
    <div className="flex items-start gap-2 min-w-0">
      <span className="text-text-muted text-xs w-24 shrink-0 pt-0.5">{label}</span>
      <span className={`text-xs text-text-primary truncate ${mono ? 'font-mono' : ''}`} title={value}>{value || 'N/A'}</span>
    </div>
  )
}

function Banner({ tone, children }: { tone: 'warn' | 'bad'; children: React.ReactNode }) {
  const cls = tone === 'bad' ? 'bg-danger/10 border-danger/20 text-danger' : 'bg-warn/10 border-warn/20 text-warn'
  return (
    <div className={`border rounded-sm px-3 py-2 text-xs flex items-start gap-2 ${cls}`}>
      <AlertTriangle size={13} className="shrink-0 mt-0.5" />
      <span>{children}</span>
    </div>
  )
}
