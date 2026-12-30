/** How a server looks up the names of the sites users open (State in internal/resolver). */
export interface NamesState {
  secure: boolean; // over HTTPS
  own?: string[]; // its own DNS, which stays because it may have been chosen on purpose
  held?: boolean; // DUNVEX_DNS=system stands in its service
}
type Told = (NamesState | null | undefined)[]; // null: an older server, which does not tell

/** Whether the one switch for it is on. The choice "" leaves it to each server. */
export const namesOn = (choice: string, servers: Told): boolean =>
  choice === "" ? !servers.some((s) => s && !s.secure) : choice === "https";

/** What is saved when the switch is put there; back where it was found, the choice is the one it was. */
export const namesChoice = (on: boolean, saved: string, servers: Told): string =>
  on === namesOn(saved, servers) ? saved : on ? "https" : "system";
