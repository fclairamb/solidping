import { useTranslation } from "react-i18next";
import { useCheckGroupSlugSuggestion } from "@/api/hooks";
import { useDebounce } from "@/lib/use-debounce";

/**
 * What the New Group dialogs show while the slug field is empty: the slug the
 * server will generate for the typed name, and a hint that says so (and that
 * a -2, -3, ... suffix was added because the plain one is taken).
 *
 * The slug field is never pre-filled from the name: a pre-filled value is sent
 * as a slug the user chose, which the server refuses when it is taken or too
 * short instead of deriving a free one.
 */
export function useCheckGroupSlugPreview(org: string, name: string, slug: string) {
  const { t } = useTranslation("checks");
  const debouncedName = useDebounce(name.trim(), 250);
  const slugEmpty = slug.trim() === "";
  const { data } = useCheckGroupSlugSuggestion(org, slugEmpty ? debouncedName : "");

  const suggestion = slugEmpty && debouncedName !== "" ? data : undefined;

  return {
    placeholder: suggestion?.slug ?? "prod-eu-west",
    hint: suggestion
      ? suggestion.taken
        ? t("dialog.groupSlugWillBeSuffixed", { base: suggestion.base, slug: suggestion.slug })
        : t("dialog.groupSlugWillBe", { slug: suggestion.slug })
      : undefined,
  };
}
