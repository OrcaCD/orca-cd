import {
	columnVisibilityFeature,
	createExpandedRowModel,
	rowExpandingFeature,
	tableFeatures,
} from "@tanstack/react-table";

export const applicationEventsTableFeatures = tableFeatures({
	columnVisibilityFeature,
	rowExpandingFeature,
	expandedRowModel: createExpandedRowModel(),
});
