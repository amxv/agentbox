"use client";

import { useEffect, useEffectEvent } from "react";
import { pollWhileAttended, type AttendedPollingOptions } from "@/lib/attended-polling";

/** Polls while someone is at the page, for as long as the component is on screen. */
export function useAttendedPolling({ intervalMs, check }: AttendedPollingOptions) {
  const onCheck = useEffectEvent(check);
  useEffect(() => pollWhileAttended({ intervalMs, check: (options) => onCheck(options) }), [intervalMs]);
}
