/**
 * What people shared to Agentbox from other apps on this device, from the
 * moment `public/sw.js` receives it until it is posted or discarded.
 *
 * The service worker saves each share as it came. The board then writes its
 * text into a draft, which keeps the share's ID, and the files stay here
 * because a draft can only hold text.
 *
 * Nobody may be signed in when a share arrives. It belongs to the first
 * person who opens the board after that, and goes when somebody else does.
 */

// Keep these three in sync with public/sw.js.
export const SHARES_CACHE = "agentbox-shares";
export const SHARE_TARGET = "/share-target";
export const SHARE_PARAM = "share";

/** Whose shares these are, and which of them are in a draft already. */
const CLAIM = "/agentbox-shares-claim";

type Claim = { userId: string; ids: string[] };
type Shares = Pick<CacheStorage, "has" | "open" | "delete">;

export type Share = { id: string; title: string; text: string; files: File[] };

/** Forms arrive with Windows line endings, whatever the text had before. */
function field(form: FormData, name: string) {
  const value = form.get(name);
  return typeof value === "string" ? value.replace(/\r\n?/g, "\n").trim() : "";
}

/** Android has no field for a link. Apps put it in the text, or after the title. */
async function parseShare(id: string, response: Response): Promise<Share> {
  const form = await response.formData();
  const title = field(form, "title").replace(/\s+/g, " ");
  const text = field(form, "text");
  const url = field(form, "url");
  return {
    id,
    title,
    text: [text, text.includes(url) ? "" : url].filter(Boolean).join("\n\n"),
    files: form.getAll("files").filter((value): value is File => typeof value !== "string" && Boolean(value.name || value.size))
  };
}

/** Most devices never receive a share, and get no cache for one. */
async function openShares(caches: Shares) {
  return await caches.has(SHARES_CACHE) ? caches.open(SHARES_CACHE) : null;
}

async function readClaim(cache: Cache): Promise<Claim | null> {
  const saved = await cache.match(CLAIM);
  return saved ? await saved.json() as Claim : null;
}

/** Removes the shares that someone else had already seen on this device. */
export async function dropOthersShares(caches: Shares, userId: string) {
  const cache = await openShares(caches);
  const claim = cache && await readClaim(cache);
  if (!claim || claim.userId === userId) return;
  await Promise.all([CLAIM, ...claim.ids].map((id) => cache.delete(id)));
}

/**
 * Gives each new share to `accept`, oldest first, and remembers that it did.
 * One that can't be accepted is removed, so that it doesn't fail on every visit.
 */
export async function takeNewShares(caches: Shares, userId: string, accept: (share: Share) => void) {
  await dropOthersShares(caches, userId);
  const cache = await openShares(caches);
  if (!cache) return;
  const present = (await cache.keys()).map(({ url }) => new URL(url).pathname).filter((id) => id !== CLAIM);
  const taken = ((await readClaim(cache))?.ids ?? []).filter((id) => present.includes(id));
  for (const id of present.filter((id) => !taken.includes(id))) {
    try {
      accept(await parseShare(id, (await cache.match(id))!));
    } catch (error) {
      await cache.delete(id);
      throw error;
    }
    taken.push(id);
    await cache.put(CLAIM, Response.json({ userId, ids: taken } satisfies Claim));
  }
}

/** The files of these shares, in the order in which they were shared. */
export async function readSharedFiles(caches: Shares, ids: string[]) {
  const cache = await openShares(caches);
  if (!cache) return [];
  const shares = await Promise.all(ids.map(async (id) => {
    const saved = await cache.match(id);
    return saved ? (await parseShare(id, saved)).files : [];
  }));
  return shares.flat();
}

/** For shares that were posted or discarded. */
export async function removeShares(caches: Shares, ids: string[]) {
  const cache = await openShares(caches);
  if (cache) await Promise.all(ids.map((id) => cache.delete(id)));
}

/** For signing out. */
export async function removeAllShares(caches: Shares) {
  await caches.delete(SHARES_CACHE);
}
