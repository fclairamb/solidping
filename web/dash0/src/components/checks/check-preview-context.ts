import { createContext, useContext } from "react";

/**
 * Split view of the checks list (issue 154, step 3). When `active`, a click on
 * a row name previews the check beside the list instead of opening its page;
 * the rows read it through this context rather than through every section's
 * props, like the row selection.
 */
export interface ChecksPreview {
  active: boolean;
  /** Uid of the previewed check, if any. */
  previewUid: string | undefined;
  select: (uid: string) => void;
}

export const ChecksPreviewContext = createContext<ChecksPreview>({
  active: false,
  previewUid: undefined,
  select: () => undefined,
});

export function useChecksPreview(): ChecksPreview {
  return useContext(ChecksPreviewContext);
}
