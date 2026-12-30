import { expect, type Page } from "@playwright/test"

// The steps that tests share to drive a charger of the site Bay.
export const open = async (page: Page, id: string) => {
  await page.getByRole("navigation").getByRole("link", { name: "Chargers" }).click()
  await page.getByRole("link", { name: id + " on Bay", exact: true }).click()
  await expect(page.getByRole("region", { name: id + " on Bay" }).getByText("Online", { exact: true })).toBeVisible()
}
export const connector = (page: Page, evse: number, number = 1) =>
  page.locator(".connector").filter({ has: page.getByRole("group", { name: `Simulate EVSE ${evse}, connector ${number}` }) })
export const press = (page: Page, evse: number, name: string, number = 1) =>
  connector(page, evse, number).getByRole("button", { name, exact: true }).click()
export const fact = (page: Page, evse: number, label: string) =>
  connector(page, evse).locator("dl > div").filter({ has: page.getByText(label, { exact: true }) }).locator("dd")
