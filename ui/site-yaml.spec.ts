import { expect, test } from "@playwright/test"
import { addEntry, change, mistakes, readSite } from "./src/site-yaml"

const text = `# My depot
name: Depot   # shown everywhere
csms:
  url: \${CSMS_URL}
  password: "\${CSMS_PASSWORD}"

# The chargers
chargers:
  fast:   # by the entrance
    model: ./fast.yaml
    id: "FAST-{n:03}"
    count: 3
    settings:
      heartbeatInterval: 5m
    state: { connection: offline }

  # Old ones
  slow: { model: ./slow.yaml, ids: [A, B], csms: { url: "ws://old" } }
`

test("the form reads both styles of a mixed site", () => {
  expect(readSite(text)).toMatchObject({
    name: "Depot", url: "${CSMS_URL}", password: true, speed: "", others: [],
    entries: [
      { name: "fast", id: "FAST-{n:03}", count: "3", ids: undefined, simple: true, others: ["settings", "state"] },
      { name: "slow", ids: ["A", "B"], url: "ws://old", simple: true, others: [] },
    ],
  })
  expect(readSite("a: 1")).toBeUndefined()
  expect(mistakes("a: 1\nb: [")).toMatchObject([{ line: 2 }])
})

test("a change touches only its own setting", () => {
  const swap = (from: string, to: string) => {
    expect(text).toContain(from)
    return text.replace(from, () => to)
  }
  const cases: [string[], Parameters<typeof change>[2], string][] = [
    [["name"], "North: 1", swap("name: Depot ", 'name: "North: 1" ')],
    [["speed"], 60, swap('PASSWORD}"\n', 'PASSWORD}"\nspeed: 60\n')],
    [["csms", "insecureSkipVerify"], true, swap('PASSWORD}"\n', 'PASSWORD}"\n  insecureSkipVerify: true\n')],
    [["chargers", "fast", "count"], 12, swap("count: 3", "count: 12")],
    [["chargers", "fast", "count"], undefined, swap("    count: 3\n", "")],
    [["chargers", "fast", "csms", "url"], "ws://x", swap("    settings:", "    csms:\n      url: ws://x\n    settings:")],
    [["chargers", "fast", "ids"], ["X", "Y 1"], swap("    settings:", '    ids: [X, "Y 1"]\n    settings:')],
    [["chargers", "slow", "ids"], ["C"], swap("[A, B]", "[C]")],
    [["chargers", "slow", "ids"], undefined, swap("ids: [A, B], ", "")],
    [["chargers", "slow", "csms", "url"], undefined, swap(', csms: { url: "ws://old" }', "")],
    [["chargers", "slow", "ev"], "van", swap('"ws://old" } }', '"ws://old" }, ev: van }')],
    [["chargers", "fast"], undefined, text.replace(/ {2}fast:[^]*offline }\n/, "")],
  ]
  for (const [path, value, want] of cases) expect(change(text, path, value), path.join(".")).toBe(want)
  const added = addEntry(text, "./new.yaml")
  expect(added.text).toBe(text + '  group-3:\n    model: ./new.yaml\n    id: ""\n')
  expect(change(added.text, ["chargers", "group-3", "id"], "N").endsWith("    id: N\n")).toBe(true)
})

test("settings that are written elsewhere are left to the text", () => {
  const shared = "name: x\nbase: &b { model: m }\nchargers:\n  a: *b\n  b: { <<: *b, id: B }\n  c: { model: m }\n"
  expect(readSite(shared)?.entries.map(({ simple }) => simple)).toEqual([false, false, true])
})
