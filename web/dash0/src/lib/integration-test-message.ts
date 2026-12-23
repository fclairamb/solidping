import type { TFunction } from "i18next";

/** The `code` values of a telegram-bot test or "Find my chat" failure, and the
 *  `integrations` key of the sentence each one means. */
const TELEGRAM_ERROR_KEYS: Record<string, string> = {
  TELEGRAM_CHAT_IS_BOT: "telegramError.chatIsBot",
  TELEGRAM_CHAT_NOT_FOUND: "telegramError.chatNotFound",
  TELEGRAM_BOT_BLOCKED: "telegramError.botBlocked",
  TELEGRAM_UNAUTHORIZED: "telegramError.unauthorized",
  TELEGRAM_RATE_LIMITED: "telegramError.rateLimited",
  TELEGRAM_UNREACHABLE: "telegramError.unreachable",
  TELEGRAM_WEBHOOK_ACTIVE: "telegramError.webhookActive",
};

/** The translated sentence for a failure code, or undefined for a code with
 *  none (the caller then shows the server's `error`). */
export function integrationErrorMessage(
  code: string | undefined,
  t: TFunction,
): string | undefined {
  if (!code || !Object.prototype.hasOwnProperty.call(TELEGRAM_ERROR_KEYS, code)) return undefined;
  return t(TELEGRAM_ERROR_KEYS[code], { ns: "integrations" });
}
