// "Collect evidence automatically" (spec 2026-12-16-33): explains the read-only
// evidence token, links to the token page and the docs, and lists the
// organization's evidence tokens so an admin sees which collectors exist.
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { BookOpen, KeyRound } from "lucide-react";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useEvidenceTokens } from "@/api/hooks";
import { formatRelativeTime } from "@/lib/time-ago";

export function EvidenceApiCard({ org }: { org: string }) {
  const { t } = useTranslation("org");
  const { t: tCommon } = useTranslation("common");
  const { data: tokens, isLoading } = useEvidenceTokens(org);

  const date = (value?: string | null) => (value ? new Date(value).toLocaleDateString() : "—");

  return (
    <Card data-testid="evidence-api-card">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <KeyRound className="h-5 w-5" />
          {t("compliance.evidenceApi.title")}
        </CardTitle>
        <CardDescription>{t("compliance.evidenceApi.description")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap gap-2">
          <Button asChild size="sm" data-testid="evidence-api-tokens-button">
            <Link to="/orgs/$org/account/tokens" params={{ org }} data-testid="evidence-api-tokens-link">
              <KeyRound className="h-4 w-4 mr-1" />
              {t("compliance.evidenceApi.createToken")}
            </Link>
          </Button>
          <Button asChild size="sm" variant="outline" data-testid="evidence-api-docs-button">
            <a
              href="https://docs.solidping.io/features/evidence-api"
              target="_blank"
              rel="noopener noreferrer"
              data-testid="evidence-api-docs-link"
            >
              <BookOpen className="h-4 w-4 mr-1" />
              {t("compliance.evidenceApi.docs")}
            </a>
          </Button>
        </div>

        {isLoading ? null : tokens && tokens.length > 0 ? (
          <div className="rounded-md border">
            <Table data-testid="evidence-tokens-table">
              <TableHeader>
                <TableRow>
                  <TableHead>{t("compliance.evidenceApi.name")}</TableHead>
                  <TableHead>{t("compliance.evidenceApi.owner")}</TableHead>
                  <TableHead>{t("compliance.evidenceApi.created")}</TableHead>
                  <TableHead>{t("compliance.evidenceApi.lastUsed")}</TableHead>
                  <TableHead>{t("compliance.evidenceApi.expires")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tokens.map((token) => (
                  <TableRow key={token.uid} data-testid="evidence-token-row" data-token-name={token.name}>
                    <TableCell className="font-medium">{token.name}</TableCell>
                    <TableCell className="text-muted-foreground">{token.ownerEmail}</TableCell>
                    <TableCell className="text-muted-foreground">{date(token.createdAt)}</TableCell>
                    <TableCell className="text-muted-foreground">
                      {token.lastUsedAt
                        ? formatRelativeTime(new Date(token.lastUsedAt), tCommon)
                        : t("compliance.evidenceApi.never")}
                    </TableCell>
                    <TableCell className="text-muted-foreground">
                      {token.expiresAt ? date(token.expiresAt) : t("compliance.evidenceApi.noExpiry")}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground" data-testid="evidence-tokens-empty">
            {t("compliance.evidenceApi.none")}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
