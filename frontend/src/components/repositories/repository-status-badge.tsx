import { StatusBadge } from "@/components/status-badge";
import { repositorySyncIndicators, type RepositorySyncStatus } from "@/lib/repositories";

export function RepositoryStatusBadge({ status }: { status: RepositorySyncStatus }) {
	return <StatusBadge status={repositorySyncIndicators[status]} />;
}
