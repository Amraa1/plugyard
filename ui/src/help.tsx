import { ExternalLink } from "lucide-react"
import { Button } from "./button"
import { format, messages } from "./messages"
import { terms } from "./terms"

const text = messages.help
const commands = [
  [terms.sites, text.sites],
  [terms.ps, text.ps],
  [terms.ui, text.ui],
  [terms.uiStop, text.stop],
  [terms.help, text.all],
]

export function Help({ version }: { version: string }) {
  return (
    <div className="page">
      <h1>{messages.pages.help}</h1>
      <section className="card">
        <h2>{text.docs}</h2>
        <p className="hint">{format(text.docsHint, { ocpp: terms.ocpp })}</p>
        <Button asChild size="text" className="mt-3">
          <a href={terms.docs} target="_blank" rel="noreferrer">
            <ExternalLink />
            {text.docsLink}
          </a>
        </Button>
      </section>
      <section className="card">
        <h2>{text.commands}</h2>
        <dl className="mt-3 grid gap-3">
          {commands.map(([command, purpose]) => (
            <div key={command}>
              <dt><code>{command}</code></dt>
              <dd className="hint">{purpose}</dd>
            </div>
          ))}
        </dl>
      </section>
      <section className="card">
        <h2>{text.version}</h2>
        <code className="mt-2 block break-all">{version}</code>
      </section>
    </div>
  )
}
