"use client";

import { useRouter } from "next/navigation";

type BoardButtonProps = {
  className?: string;
  label?: string;
};

export function BoardButton({ className = "button button--solid", label = "Open board" }: BoardButtonProps) {
  const router = useRouter();

  return (
    <button className={className} type="button" onClick={() => router.push("/threads")}>
      {label}
    </button>
  );
}
