import { ExternalLink, Route } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { format, messages } from "./messages"
import { PageLink, type Address } from "./router"
import { terms } from "./terms"

const text = messages.help
const commands = [
  [terms.sites, text.sites],
  [terms.ps, text.ps],
  [terms.ui, text.ui],
  [terms.uiStop, text.stop],
  [terms.help, text.all],
]

export function Help({ version, navigate }: { version: string; navigate?: (to: Address) => void }) {
  return (
    <div className="page">
      <h1>{messages.pages.help}</h1>
      {navigate && (
        <Card>
          <CardHeader>
            <CardTitle><h2>{messages.pages.guide}</h2></CardTitle>
            <CardDescription>{format(messages.guide.intro, { csms: terms.csms })}</CardDescription>
          </CardHeader>
          <CardContent>
            <Button asChild variant="outline" size="sm">
              <PageLink page="guide" navigate={navigate}><Route />{messages.guide.open}</PageLink>
            </Button>
          </CardContent>
        </Card>
      )}
      <Card>
        <CardHeader>
          <CardTitle><h2>{text.docs}</h2></CardTitle>
          <CardDescription>{format(text.docsHint, { ocpp: terms.ocpp })}</CardDescription>
        </CardHeader>
        <CardContent>
          <Button asChild variant="outline" size="sm">
            <a href={terms.docs} target="_blank" rel="noreferrer">
              <ExternalLink />
              {text.docsLink}
            </a>
          </Button>
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle><h2>{text.commands}</h2></CardTitle></CardHeader>
        <CardContent>
          <dl className="grid gap-3">
            {commands.map(([command, purpose]) => (
              <div key={command}>
                <dt><code>{command}</code></dt>
                <dd className="text-sm text-muted-foreground">{purpose}</dd>
              </div>
            ))}
          </dl>
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle><h2>{text.version}</h2></CardTitle></CardHeader>
        <CardContent><code className="break-all">{version}</code></CardContent>
      </Card>
    </div>
  )
}
