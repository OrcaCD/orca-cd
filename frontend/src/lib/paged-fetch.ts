import { useEffect, useMemo } from "react";
import useSWRInfinite from "swr/infinite";
import { fetcher } from "./api";
import { onUpdate } from "./sse";

interface Page<T> {
	items: T[];
	hasMore: boolean;
}

const ITEMS_PER_PAGE = 20;

/** Loads a list page by page. The items are undefined while the first page is loading. */
export function usePagedFetch<T>(path: string, search: string) {
	const searchParam = search ? `&search=${encodeURIComponent(search)}` : "";
	const { data, error, isValidating, size, setSize, mutate } = useSWRInfinite<Page<T>>(
		(index: number, previousPage: Page<T> | null) =>
			previousPage && !previousPage.hasMore
				? null
				: `${path}?limit=${ITEMS_PER_PAGE}&offset=${index * ITEMS_PER_PAGE}${searchParam}`,
		fetcher<Page<T>>,
		{ keepPreviousData: true },
	);
	useEffect(() => onUpdate(path, () => void mutate()), [path, mutate]);

	return {
		items: useMemo(() => data?.flatMap((page) => page.items), [data]),
		error,
		hasMore: data?.at(-1)?.hasMore ?? false,
		loadingMore: isValidating && data !== undefined && data[size - 1] === undefined,
		loadMore: () => void setSize(size + 1),
	};
}
