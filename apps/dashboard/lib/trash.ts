/** How long a deleted thread can be restored. Keep in step with `TrashRetentionDays` on the server. */
export const TRASH_DAYS = 30;

const DAY = 24 * 60 * 60_000;

/** When a deleted thread is removed for good. */
export function removalTime(deletedAt: string) {
  return new Date(new Date(deletedAt).getTime() + TRASH_DAYS * DAY);
}

/** Who can open a thread besides its owner. */
export type Audience = { teams: string[]; public: boolean };

function joinNames(names: string[]) {
  if (names.length < 3) return names.join(" and ");
  return `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;
}

/** Says who loses access to a thread when it is deleted, and what restoring it brings back. */
export function deletionWarning(audience: Audience | "unknown") {
  if (audience === "unknown") {
    return {
      access: "Everyone it is shared with loses access at once, and a public link stops working.",
      restore: `You can restore it from the trash for ${TRASH_DAYS} days. A public link would have to be created again.`
    };
  }
  const { teams, public: hasLink } = audience;
  const teamPart = teams.length > 0 ? `Everyone in ${joinNames(teams)} loses access at once` : "";
  const access = teamPart && hasLink
    ? `${teamPart}, and the public link stops working.`
    : teamPart ? `${teamPart}.` : hasLink ? "The public link stops working at once." : "Nobody else has access to it.";
  return {
    access,
    restore: `You can restore it from the trash for ${TRASH_DAYS} days.${hasLink ? " The public link would have to be created again." : ""}`
  };
}
