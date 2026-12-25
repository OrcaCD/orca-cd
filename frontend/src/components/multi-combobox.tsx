import type { ReactNode } from "react";
import {
	Combobox,
	ComboboxChip,
	ComboboxChips,
	ComboboxChipsInput,
	ComboboxContent,
	ComboboxEmpty,
	ComboboxItem,
	ComboboxList,
	ComboboxValue,
	useComboboxAnchor,
} from "@/components/ui/combobox";

/** Selects several values, which are shown as chips, from a list that is searched by typing. */
export function MultiCombobox<T>({
	id,
	items,
	itemValue = String,
	renderItem = String,
	renderChip = String,
	value,
	onChange,
	onBlur,
	search,
	placeholder,
	empty,
	disabled,
}: {
	id?: string;
	items: T[] | undefined;
	itemValue?: (item: T) => string;
	renderItem?: (item: T) => ReactNode;
	renderChip?: (value: string) => ReactNode;
	value: string[];
	onChange: (value: string[]) => void;
	onBlur?: () => void;
	/** Set if the items are already filtered by the search text. */
	search?: { query: string; onQueryChange: (query: string) => void };
	placeholder: string;
	empty: string;
	disabled?: boolean;
}) {
	const anchor = useComboboxAnchor();
	return (
		<Combobox
			items={items}
			multiple
			autoHighlight
			value={value}
			onValueChange={onChange}
			disabled={disabled}
			{...(search && {
				filter: null,
				inputValue: search.query,
				onInputValueChange: search.onQueryChange,
			})}
		>
			<ComboboxChips ref={anchor}>
				<ComboboxValue>
					{(selected) => (
						<>
							{selected.map((item: string) => (
								<ComboboxChip key={item}>{renderChip(item)}</ComboboxChip>
							))}
							<ComboboxChipsInput
								id={id}
								onBlur={onBlur}
								placeholder={value.length === 0 ? placeholder : ""}
							/>
						</>
					)}
				</ComboboxValue>
			</ComboboxChips>
			<ComboboxContent anchor={anchor}>
				<ComboboxEmpty>{empty}</ComboboxEmpty>
				<ComboboxList>
					{(item: T) => (
						<ComboboxItem key={itemValue(item)} value={itemValue(item)}>
							{renderItem(item)}
						</ComboboxItem>
					)}
				</ComboboxList>
			</ComboboxContent>
		</Combobox>
	);
}
