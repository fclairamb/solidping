package jobtypes

import (
	"slices"

	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// jobDefinitionFactories maps each job type to a factory producing a fresh
// definition. A map keeps GetJobDefinition flat as the type set grows (a long
// switch trips the cyclomatic-complexity linter).
//
//nolint:gochecknoglobals // static lookup table, treated as a constant.
var jobDefinitionFactories = map[jobdef.JobType]func() jobdef.JobDefinition{
	jobdef.JobTypeSleep:            func() jobdef.JobDefinition { return &SleepJobDefinition{} },
	jobdef.JobTypeAIRepair:         func() jobdef.JobDefinition { return &AIRepairJobDefinition{} },
	jobdef.JobTypeEmail:            func() jobdef.JobDefinition { return &EmailJobDefinition{} },
	jobdef.JobTypeWebhook:          func() jobdef.JobDefinition { return &WebhookJobDefinition{} },
	jobdef.JobTypeStartup:          func() jobdef.JobDefinition { return &StartupJobDefinition{} },
	jobdef.JobTypeAggregation:      func() jobdef.JobDefinition { return &AggregationJobDefinition{} },
	jobdef.JobTypeStateCleanup:     func() jobdef.JobDefinition { return &StateCleanupJobDefinition{} },
	jobdef.JobTypeNotification:     func() jobdef.JobDefinition { return &NotificationJobDefinition{} },
	jobdef.JobTypeA2ATaskPoll:      func() jobdef.JobDefinition { return &A2ATaskPollJobDefinition{} },
	jobdef.JobTypeSnoozeSweep:      func() jobdef.JobDefinition { return &SnoozeSweepJobDefinition{} },
	jobdef.JobTypeEscalationStep:   func() jobdef.JobDefinition { return &EscalationStepJobDefinition{} },
	jobdef.JobTypeNetworkDiscovery: func() jobdef.JobDefinition { return &NetworkDiscoveryJobDefinition{} },
	jobdef.JobTypeIncidentResolutionNotice: func() jobdef.JobDefinition {
		return &IncidentResolutionNoticeJobDefinition{}
	},
	jobdef.JobTypeIncidentAckNotice: func() jobdef.JobDefinition {
		return &IncidentAckNoticeJobDefinition{}
	},
	jobdef.JobTypeIncidentUnackNotice: func() jobdef.JobDefinition {
		return &IncidentUnackNoticeJobDefinition{}
	},
	jobdef.JobTypeIncidentCommentNotice: func() jobdef.JobDefinition {
		return &IncidentCommentNoticeJobDefinition{}
	},
	jobdef.JobTypeIncidentReminder: func() jobdef.JobDefinition {
		return &IncidentReminderJobDefinition{}
	},
	jobdef.JobTypeNetworkDiscoveryPlan: func() jobdef.JobDefinition {
		return &NetworkDiscoveryPlanJobDefinition{}
	},
	jobdef.JobTypeNetworkDiscoveryAgentPlan: func() jobdef.JobDefinition {
		return &NetworkDiscoveryAgentPlanJobDefinition{}
	},
	jobdef.JobTypeFreeboxLanDiscovery: func() jobdef.JobDefinition { return &FreeboxLanDiscoveryJobDefinition{} },
	jobdef.JobTypeContainerDiscovery:  func() jobdef.JobDefinition { return &ContainerDiscoveryJobDefinition{} },
	jobdef.JobTypeKubernetesDiscovery: func() jobdef.JobDefinition { return &KubernetesDiscoveryJobDefinition{} },
	jobdef.JobTypeStuckJobReaper:      func() jobdef.JobDefinition { return &StuckJobReaperJobDefinition{} },
	jobdef.JobTypeJobsCleanup:         func() jobdef.JobDefinition { return &JobsCleanupJobDefinition{} },
	jobdef.JobTypeSchedulingReview: func() jobdef.JobDefinition {
		return &SchedulingReviewJobDefinition{}
	},
	jobdef.JobTypeEventsCleanup:      func() jobdef.JobDefinition { return &EventsCleanupJobDefinition{} },
	jobdef.JobTypeDemoCleanup:        func() jobdef.JobDefinition { return &DemoCleanupJobDefinition{} },
	jobdef.JobTypeSupportCleanup:     func() jobdef.JobDefinition { return &SupportCleanupJobDefinition{} },
	jobdef.JobTypeCustomDomainVerify: func() jobdef.JobDefinition { return &CustomDomainVerifyJobDefinition{} },
	jobdef.JobTypeAgentGC:            func() jobdef.JobDefinition { return &AgentGCJobDefinition{} },
	jobdef.JobTypeAgentOutdatedSweep: func() jobdef.JobDefinition { return &AgentOutdatedSweepJobDefinition{} },
	jobdef.JobTypeAgentSealingKeySweep: func() jobdef.JobDefinition {
		return &AgentSealingKeySweepJobDefinition{}
	},
	jobdef.JobTypeIncidentPublish: func() jobdef.JobDefinition { return &IncidentPublishJobDefinition{} },
	jobdef.JobTypeAbandonedResultReaper: func() jobdef.JobDefinition {
		return &AbandonedResultReaperJobDefinition{}
	},
	jobdef.JobTypeUptimeReport: func() jobdef.JobDefinition {
		return &UptimeReportJobDefinition{}
	},
	jobdef.JobTypeReportTestSend: func() jobdef.JobDefinition {
		return &ReportTestSendJobDefinition{}
	},
	jobdef.JobTypeSLOBurnEval: func() jobdef.JobDefinition {
		return &SLOBurnEvalJobDefinition{}
	},
	jobdef.JobTypeDegradedEval: func() jobdef.JobDefinition {
		return &DegradedEvalJobDefinition{}
	},
	jobdef.JobTypeCheckFreshnessSweep: func() jobdef.JobDefinition {
		return &CheckFreshnessSweepJobDefinition{}
	},
	jobdef.JobTypeRegionHealthSweep: func() jobdef.JobDefinition {
		return &RegionHealthSweepJobDefinition{}
	},
	jobdef.JobTypePlatformWatchdog: func() jobdef.JobDefinition {
		return &PlatformWatchdogJobDefinition{}
	},
	jobdef.JobTypeOperatorNotice: func() jobdef.JobDefinition {
		return &OperatorNoticeJobDefinition{}
	},
	jobdef.JobTypeUsage: func() jobdef.JobDefinition { return &UsageJobDefinition{} },
	jobdef.JobTypeAuditStreamSweep: func() jobdef.JobDefinition {
		return &AuditStreamSweepJobDefinition{}
	},
	jobdef.JobTypeAuditStreamDelivery: func() jobdef.JobDefinition {
		return &AuditStreamDeliveryJobDefinition{}
	},
}

// GetJobDefinition retrieves a job definition by type.
//
//nolint:ireturn // registry pattern returns the JobDefinition interface
func GetJobDefinition(jobType jobdef.JobType) (jobdef.JobDefinition, bool) {
	factory, ok := jobDefinitionFactories[jobType]
	if !ok {
		return nil, false
	}

	return factory(), true
}

// RegisteredTypes returns every job type this binary can run, sorted. The job
// worker restricts its claims to them, so a replica never claims a job type
// that only a newer release knows (rolling deploys run two versions at once).
func RegisteredTypes() []string {
	types := make([]string, 0, len(jobDefinitionFactories))
	for jobType := range jobDefinitionFactories {
		types = append(types, string(jobType))
	}

	slices.Sort(types)

	return types
}
