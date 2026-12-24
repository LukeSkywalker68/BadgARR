import { api } from "./state";
import { profileBody, type Profile, type ProfileSummary } from "./types";

const LONGEST = 80; // a profile's name

/** copyAs makes a new profile from another one's data. A name already in use gets a number. */
export async function copyAs(name: string, packUrl: string, packName: string, data: Profile["data"]): Promise<Profile> {
  const taken = new Set((await api.get<{ profiles: ProfileSummary[] }>("/api/profiles")).profiles.map((x) => x.name));
  const named = (end: string) => name.slice(0, LONGEST - end.length) + end;
  let n = named("");
  for (let i = 2; taken.has(n); i++) n = named(` (${i})`);
  return api.post<Profile>("/api/profiles", profileBody(n, packUrl, packName, data));
}
