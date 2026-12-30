// Names that must read the same in every language: protocols, commands and
// configuration. Interface text belongs in messages.ts.
export const terms = {
  product: "Plugyard",
  csms: "CSMS",
  evse: "EVSE",
  ui: "plugyard ui",
  uiStop: "plugyard ui stop",
  sites: "plugyard sites",
  ps: "plugyard ps -a",
  siteUp: "plugyard site up",
  run: "plugyard run",
  runPassword: "plugyard run --password",
  exampleID: "CP-1",
  help: "plugyard --help",
  dataDir: "PLUGYARD_DATA_DIR",
  ocpp: "OCPP",
  ws: "ws://",
  wss: "wss://",
  exampleURL: "ws://localhost:9000/ocpp",
  docs: "https://amraa1.github.io/plugyard/",
}

export function power(watts: number) {
  return (watts / 1000).toLocaleString(undefined, { maximumFractionDigits: 2 }) + " kW"
}

export function energy(wattHours: number) {
  return (wattHours / 1000).toLocaleString(undefined, { maximumFractionDigits: 3 }) + " kWh"
}

export function protocolName(version: string) {
  return "OCPP " + (version === "1.6" ? "1.6J" : version)
}
