import type { PostedVia } from "./thread-source";

type Post = { id: string; created_by_user_id?: string; posted_via?: PostedVia };

/** Whether someone wrote a post themselves. An agent posts under the same user as the person it works for. */
function wroteByHand(post: Post, userId: string | undefined) {
  return userId !== undefined && post.created_by_user_id === userId && (post.posted_via === "dashboard" || post.posted_via === "raycast");
}

/** The first post that is new to a person, among those they haven't been shown. What they wrote themselves is not. */
export function firstNewPost<T extends Post>(unseen: T[], userId: string | undefined): T | undefined {
  return unseen.find((post) => !wroteByHand(post, userId));
}
