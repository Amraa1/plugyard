import { useId, useState, type ReactNode } from "react"
import { ChevronRight, CircleCheck, RotateCw, TriangleAlert, Wifi, WifiOff } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import type { Details } from "./details"
import { useAct, type ActionRequest } from "./drive"
import { format, messages } from "./messages"
import { terms } from "./terms"

const text = messages.disrupt
export type Run = (action: string, more?: Partial<ActionRequest>) => void

export function Choice<Key extends string>({ label, options, value, onChange }: {
  label: string; options: Partial<Record<Key, string>>; value: Key; onChange: (value: Key) => void
}) {
  return (
    <NativeSelect size="sm" aria-label={label} value={value} onChange={(event) => onChange(event.target.value as Key)}>
      {(Object.keys(options) as Key[]).map((key) => <NativeSelectOption key={key} value={key}>{options[key]}</NativeSelectOption>)}
    </NativeSelect>
  )
}

// useFault holds a fault to report and the fields that describe it.
export function useFault() {
  const [kind, setKind] = useState<keyof typeof text.kinds>("ground-failure")
  const [effect, setEffect] = useState<keyof typeof text.effects>("usual")
  const [info, setInfo] = useState("")
  const [vendorCode, setVendorCode] = useState("")
  const fault = {
    kind, info: info.trim(), vendorCode: vendorCode.trim(),
    stopsCharging: effect === "usual" ? undefined : effect === "stops",
  }
  const fields = (
    <>
      <Choice label={text.fault} options={text.kinds} value={kind} onChange={setKind} />
      <Choice label={text.effect} options={text.effects} value={effect} onChange={setEffect} />
      <Input aria-label={text.info} placeholder={text.info} className="h-8 min-w-32 flex-1" maxLength={50}
        value={info} onChange={(event) => setInfo(event.target.value)} />
      <Input aria-label={text.vendorCode} placeholder={text.vendorCode} className="h-8 min-w-32 flex-1" maxLength={50}
        value={vendorCode} onChange={(event) => setVendorCode(event.target.value)} />
    </>
  )
  return { fault, fields }
}

function FaultFields({ fault, busy, run }: { fault: unknown; busy: boolean; run: Run }) {
  const report = useFault()
  return (
    <form className="flex flex-wrap gap-2" onSubmit={(event) => {
      event.preventDefault()
      run("fault", { fault: report.fault })
    }}>
      {report.fields}
      <Button size="sm" type="submit" variant="outline" aria-disabled={busy}>
        <TriangleAlert data-icon="inline-start" />{text.report}
      </Button>
      {!!fault && (
        <Button size="sm" type="button" variant="outline" aria-disabled={busy} onClick={() => run("clear")}>
          <CircleCheck data-icon="inline-start" />{text.clear}
        </Button>
      )}
    </form>
  )
}

// FaultControl reports and clears the fault of one connector.
export function FaultControl(props: { fault: unknown; busy: boolean; run: Run }) {
  return (
    <details className="disrupt" open={props.fault ? true : undefined}>
      <summary><ChevronRight size={14} />{text.faultTitle}</summary>
      <FaultFields {...props} />
    </details>
  )
}

// Disrupt interrupts a charger as a whole.
export function Disrupt({ charger, power, onExpired }: { charger: Details; power: ReactNode; onExpired: () => void }) {
  const { busy, run, result } = useAct(charger, {}, onExpired)
  const [seconds, setSeconds] = useState<keyof typeof text.durations>("0")
  const [step, setStep] = useState<keyof typeof text.steps>("download")
  const id = useId()
  const offline = charger.connection === "offline"
  const legacy = charger.protocol === "1.6"
  const { signature, ...common } = text.steps
  const group = (name: string, label: string, children: ReactNode, hint?: string) => (
    <div role="group" aria-labelledby={id + name} className="grid gap-2">
      <h3 id={id + name}>{label}</h3>
      {children}
      {hint && <p>{hint}</p>}
    </div>
  )
  return (
    <details className="drive disrupt">
      <summary><ChevronRight size={14} />{text.title}</summary>
      {group("network", text.network, (
        <div className="flex flex-wrap gap-2">
          {offline ? (
            <Button size="sm" variant="outline" aria-disabled={busy} onClick={() => void run("online")}>
              <Wifi data-icon="inline-start" />{text.online}
            </Button>
          ) : (
            <>
              <Choice label={text.offlineFor} options={text.durations} value={seconds} onChange={setSeconds} />
              <Button size="sm" variant="outline" aria-disabled={busy} onClick={() => void run("offline", { seconds: Number(seconds) })}>
                <WifiOff data-icon="inline-start" />{text.offline}
              </Button>
            </>
          )}
        </div>
      ), text.networkHint)}
      {group("power", text.power, (
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="outline" aria-disabled={busy} onClick={() => void run("reboot")}>
            <RotateCw data-icon="inline-start" />{text.reboot}
          </Button>
          {power}
        </div>
      ), text.rebootHint)}
      {group("fault", text.chargerFault, <FaultFields fault={charger.fault} busy={busy} run={run} />)}
      {group("firmware", text.firmware, (
        <div className="flex flex-wrap gap-2">
          <Choice label={text.step} options={legacy ? common : { ...common, signature }} value={step} onChange={setStep} />
          <Button size="sm" variant="outline" aria-disabled={busy} onClick={() => void run("fail", { fail: step })}>
            <TriangleAlert data-icon="inline-start" />{text.fail}
          </Button>
        </div>
      ), format(text.failHint, { csms: terms.csms }) + (legacy ? " " + format(text.noSignature, { ocpp: terms.ocpp }) : ""))}
      {result}
    </details>
  )
}
