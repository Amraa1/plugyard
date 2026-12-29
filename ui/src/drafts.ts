// Draft is an edited text that is not saved yet, with the file it was made
// from. Drafts stay in the memory of the page while the user looks elsewhere.
export type Draft = { base: string; version: string; text: string }

export const drafts = new Map<string, Draft>()

window.addEventListener("beforeunload", (event) => {
  if (drafts.size) event.preventDefault()
})
