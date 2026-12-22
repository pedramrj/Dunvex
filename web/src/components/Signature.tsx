// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
// Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.

import { VERSION_LABEL } from "../lib/api";
import { cx } from "../lib/format";

/** The project's source: the small GitHub mark at the foot of every page opens it. */
export const REPO_URL = "https://github.com/pedramrj/Dunvex";

/**
 * The line at the foot of every page: the product, its maker, the version that
 * is running (the server puts it in the page, so an update changes it), and a
 * small link to the source.
 */
export function Signature({ className }: { className?: string }) {
  return (
    <p className={cx("flex items-center justify-center gap-2 text-[11.5px] text-ink3", className)} dir="ltr" translate="no">
      <span>
        Dunvex · Powered by Pedram · <span className="mono">{VERSION_LABEL}</span>
      </span>
      <a href={REPO_URL} target="_blank" rel="noopener noreferrer" aria-label="Dunvex on GitHub" data-tip="GitHub"
        className="grid place-items-center size-6 -m-1.5 rounded-md opacity-70 hover:opacity-100 hover:text-ink focus-visible:opacity-100 transition-[opacity,color] duration-150">
        <GitHubMark className="size-3" />
      </a>
    </p>
  );
}

/** GitHub's mark (Octicons mark-github). */
export function GitHubMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 16 16" className={className} fill="currentColor" aria-hidden="true" focusable="false">
      <path d="M8 0c4.42 0 8 3.58 8 8a8.013 8.013 0 0 1-5.45 7.59c-.4.08-.55-.17-.55-.38 0-.27.01-1.13.01-2.2 0-.75-.25-1.23-.54-1.48 1.78-.2 3.65-.88 3.65-3.95 0-.88-.31-1.59-.82-2.15.08-.2.36-1.02-.08-2.12 0 0-.67-.22-2.2.82-.64-.18-1.32-.27-2-.27-.68 0-1.36.09-2 .27-1.53-1.03-2.2-.82-2.2-.82-.44 1.1-.16 1.92-.08 2.12-.51.56-.82 1.28-.82 2.15 0 3.06 1.86 3.75 3.64 3.95-.23.2-.44.55-.51 1.07-.46.21-1.61.55-2.33-.66-.15-.24-.6-.83-1.23-.82-.67.01-.27.38.01.53.34.19.73.9.82 1.13.16.45.68 1.31 2.69.94 0 .67.01 1.3.01 1.49 0 .21-.15.45-.55.38A7.995 7.995 0 0 1 0 8c0-4.42 3.58-8 8-8Z" />
    </svg>
  );
}
