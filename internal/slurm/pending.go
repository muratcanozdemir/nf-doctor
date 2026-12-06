package slurm

import "strings"

// NeverStarts reports whether a job pending for this squeue reason will not
// start while the limit or setting stays as it is: a per-job limit, or an
// account, QOS or partition the job may not use.
func NeverStarts(reason string) bool {
	return strings.Contains(reason, "PerJob") || strings.HasPrefix(reason, "Invalid") ||
		reason == "PartitionNodeLimit" || reason == "PartitionTimeLimit" || reason == "AccountNotAllowed" ||
		reason == "QOSNotAllowed" || reason == "BadConstraints"
}

// pendingMeaning explains the squeue reasons people meet most.
var pendingMeaning = map[string]string{
	"Priority":                      "waiting for higher-priority jobs",
	"Resources":                     "waiting for nodes to free up",
	"Dependency":                    "waiting for another job",
	"DependencyNeverSatisfied":      "a job it depends on failed, so it will never run",
	"BeginTime":                     "its start time is in the future",
	"JobHeldUser":                   "held by its owner (scontrol release)",
	"JobHeldAdmin":                  "held by an admin",
	"ReqNodeNotAvail":               "the nodes it can use are down, drained or reserved",
	"Reservation":                   "waiting for a reservation",
	"PartitionDown":                 "the partition is down",
	"PartitionInactive":             "the partition is inactive",
	"QOSMaxJobsPerUserLimit":        "you have as many jobs running as the QOS allows",
	"QOSMaxSubmitJobPerUserLimit":   "you have as many jobs queued as the QOS allows",
	"AssocMaxJobsLimit":             "your account has as many jobs running as it may",
	"AssocGrpCPULimit":              "your account's group is using all the CPUs it may",
	"AssocGrpMemLimit":              "your account's group is using all the memory it may",
	"AssocGrpCpuLimit":              "your account's group is using all the CPUs it may",
	"QOSGrpCpuLimit":                "the QOS is using all the CPUs it may",
	"QOSGrpMemLimit":                "the QOS is using all the memory it may",
	"PartitionNodeLimit":            "it asks for more nodes than the partition allows",
	"PartitionTimeLimit":            "it asks for more time than the partition allows",
	"QOSMaxCpuPerJobLimit":          "it asks for more CPUs than the QOS allows a job",
	"QOSMaxMemoryPerJob":            "it asks for more memory than the QOS allows a job",
	"QOSMaxWallDurationPerJobLimit": "it asks for more time than the QOS allows a job",
	"InvalidAccount":                "the account is not valid for you",
	"InvalidQOS":                    "the QOS is not valid for you",
}

// PendingMeaning explains a squeue pending reason in words, or returns "".
func PendingMeaning(reason string) string {
	if m, ok := pendingMeaning[reason]; ok {
		return m
	}
	if NeverStarts(reason) {
		return "a limit it exceeds keeps it from starting"
	}
	return ""
}
