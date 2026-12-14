import { createExpandedRowModel, rowExpandingFeature, tableFeatures } from "@tanstack/react-table";

export const auditLogTableFeatures = tableFeatures({
	rowExpandingFeature,
	expandedRowModel: createExpandedRowModel(),
});
