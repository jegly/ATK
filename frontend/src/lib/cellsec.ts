// Reference data + helpers for the cellular network security UI.
// The backend (backend_cellsec.go) decodes what the modem reported; this file
// holds the static "what does each identifier mean" tables shown to the user.

import type { CellTone, CellSecurityReport } from './types'

export interface AlgoRef { code: string; name: string; meaning: string; tone: CellTone }

export const NR_CIPHERS: AlgoRef[] = [
  { code: 'NEA0', name: 'NULL encryption', meaning: 'No encryption. Anyone nearby with a radio can read the traffic.', tone: 'bad' },
  { code: 'NEA1', name: 'SNOW 3G',         meaning: '128-bit SNOW 3G stream cipher.', tone: 'good' },
  { code: 'NEA2', name: 'AES-128',         meaning: '128-bit AES in counter mode. The most widely used.', tone: 'good' },
  { code: 'NEA3', name: 'ZUC-128',         meaning: '128-bit ZUC stream cipher. Optional; mainly deployed in China.', tone: 'good' },
]

export const NR_INTEGRITY: AlgoRef[] = [
  { code: 'NIA0', name: 'NULL integrity', meaning: 'No integrity protection. Signalling can be forged or altered. Only allowed for emergency calls.', tone: 'bad' },
  { code: 'NIA1', name: 'SNOW 3G',        meaning: '128-bit SNOW 3G based message authentication.', tone: 'good' },
  { code: 'NIA2', name: 'AES-CMAC',       meaning: '128-bit AES-CMAC message authentication.', tone: 'good' },
  { code: 'NIA3', name: 'ZUC',            meaning: '128-bit ZUC based message authentication.', tone: 'good' },
]

export const toneText: Record<CellTone, string> = {
  good: 'text-accent-green', warn: 'text-warn', bad: 'text-danger', none: 'text-text-primary',
}

export const toneBadge: Record<CellTone, string> = {
  good: 'badge-green', warn: 'badge-yellow', bad: 'badge-red', none: 'badge-gray',
}

// Worst-of for an overall verdict.
export function worstTone(...tones: CellTone[]): CellTone {
  if (tones.includes('bad')) return 'bad'
  if (tones.includes('warn')) return 'warn'
  if (tones.includes('good')) return 'good'
  return 'none'
}

// The radio log keeps old reports, so the latest one can predate a handover
// (e.g. a 5G report while the phone is now on LTE). Flag that mismatch.
export function staleHint(r: CellSecurityReport): string {
  const gen = r.current?.generation
  const fam = r.connection?.expectedFamily
  if (!gen || !fam || r.airplaneMode) return ''
  if (gen === '5G' && fam !== 'NEA/NIA') return 'The last report is from 5G but the phone is no longer on 5G standalone. Re-check for the current cipher.'
  if (gen === '4G' && fam === 'NEA/NIA') return 'The last report is from 4G but the phone is now on 5G standalone. Re-check for the current cipher.'
  return ''
}

export function plmn(mcc: string, mnc: string): string {
  return mcc && mnc ? `${mcc}-${mnc}` : ''
}

export function bandsLabel(bands: string[], accessTech: string): string {
  if (!bands?.length) return ''
  const prefix = accessTech === 'NR' ? 'n' : accessTech === 'LTE' ? 'B' : ''
  return bands.map(b => prefix + b).join(', ')
}
