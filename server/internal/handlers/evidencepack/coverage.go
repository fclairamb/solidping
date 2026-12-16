package evidencepack

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/monitoringcoverage"
)

// coverageHeader is the column list of coverage.csv.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var coverageHeader = []string{
	"kind", "subject_uid", "subject_name", "status", "detail", "from", "to", "seconds", "actor",
}

// Row kinds of coverage.csv.
const (
	kindCheckRouting  = "check_routing"
	kindPolicyGap     = "policy_gap"
	kindMember        = "member"
	kindCheckDisabled = "check_disabled"
)

// writeCoverage writes the monitoring coverage report computed by Prepare: one
// row per finding, every check included so the auditor can sample from the
// full list.
func (s *Service) writeCoverage(archive *packWriter, pack *Pack) error {
	return archive.add(fileCoverage, func(out io.Writer) error {
		return WriteCoverageCSV(out, pack.coverage)
	})
}

// WriteCoverageCSV writes report as coverage.csv: the file of the evidence
// pack, also served by GET /orgs/:org/monitoring-coverage?format=csv so both
// are identical for the same period.
func WriteCoverageCSV(out io.Writer, report *monitoringcoverage.Report) error {
	rows := coverageRecords(report)
	records := make([][]string, 0, len(rows)+1)
	records = append(records, coverageHeader)

	for _, record := range rows {
		records = append(records, safeRecord(record))
	}

	if err := csv.NewWriter(out).WriteAll(records); err != nil {
		return fmt.Errorf("write coverage csv: %w", err)
	}

	return nil
}

func coverageRecords(report *monitoringcoverage.Report) [][]string {
	records := make([][]string, 0,
		len(report.Checks)+len(report.Policies)+len(report.Members)+len(report.DisabledChecks))

	for i := range report.Checks {
		check := &report.Checks[i]
		detail := []string{}

		if check.PolicyUID != "" {
			detail = append(detail, "policy="+check.PolicyName, "source="+string(check.PolicySource))
		}

		if len(check.Channels) > 0 {
			detail = append(detail, "channels="+strings.Join(check.Channels, ";"))
		}

		if check.Reason != "" {
			detail = append(detail, "reason="+check.Reason)
		}

		records = append(records, []string{
			kindCheckRouting, check.CheckUID, check.Name, string(check.Routing), strings.Join(detail, " "),
			"", "", "", "",
		})
	}

	for i := range report.Policies {
		records = append(records, policyRecords(&report.Policies[i])...)
	}

	for i := range report.Members {
		records = append(records, memberRecord(&report.Members[i]))
	}

	for i := range report.DisabledChecks {
		records = append(records, disabledRecords(&report.DisabledChecks[i], report.Period)...)
	}

	return records
}

func policyRecords(policy *monitoringcoverage.PolicyCoverage) [][]string {
	if len(policy.Gaps) == 0 {
		return [][]string{{
			kindPolicyGap, policy.PolicyUID, policy.Name, "ok", policyReach(policy), "", "", "", "",
		}}
	}

	records := make([][]string, 0, len(policy.Gaps))

	for i := range policy.Gaps {
		gap := &policy.Gaps[i]
		detail := gap.Detail
		if gap.Step > 0 {
			detail = "step " + strconv.Itoa(gap.Step) + ": " + detail
		}

		records = append(records, []string{
			kindPolicyGap, policy.PolicyUID, policy.Name, string(gap.Kind), detail + "; " + policyReach(policy),
			"", "", "", "",
		})
	}

	return records
}

func policyReach(policy *monitoringcoverage.PolicyCoverage) string {
	switch {
	case policy.ReachesPerson:
		return "reaches a person"
	case policy.ReachesAnyone:
		return "reaches an integration only"
	default:
		return "reaches nobody"
	}
}

func memberRecord(member *monitoringcoverage.MemberCoverage) []string {
	status := "covered"
	if member.Unreached {
		status = "unreached"
	}

	types := make([]string, 0, len(member.Channels))
	for _, channel := range member.Channels {
		types = append(types, channel.Type)
	}

	detail := "role=" + member.Role + " covered_by=" + string(member.CoveredBy) +
		" channels=" + joinSorted(types) + " email_fallback_only=" + strconv.FormatBool(member.EmailFallbackOnly)
	if member.HasUnusedMethods {
		detail += " has_unused_methods=true"
	}

	return []string{kindMember, member.UserUID, member.Email, status, detail, "", "", "", ""}
}

func disabledRecords(check *monitoringcoverage.DisabledCheck, period monitoringcoverage.Period) [][]string {
	records := make([][]string, 0, len(check.Intervals))

	for i := range check.Intervals {
		interval := &check.Intervals[i]
		end := period.To
		if interval.To != nil {
			end = *interval.To
		}

		detail := []string{}
		if interval.StartedBeforePeriod {
			detail = append(detail, "disabled before the period")
		}

		if interval.To == nil {
			detail = append(detail, "still disabled at the end of the period")
		} else {
			detail = append(detail, "enabled by "+interval.EnabledBy)
		}

		if check.Notes != "" {
			detail = append(detail, check.Notes)
		}

		from := interval.From

		records = append(records, []string{
			kindCheckDisabled, check.CheckUID, check.Name, "disabled", strings.Join(detail, "; "),
			utc(&from), utc(interval.To), strconv.FormatInt(int64(end.Sub(from)/time.Second), 10), interval.DisabledBy,
		})
	}

	return records
}
