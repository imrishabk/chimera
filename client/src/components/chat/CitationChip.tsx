export interface CitationChipProps {
  index: number;
  active?: boolean;
  onSelect: (index: number) => void;
}

export function CitationChip({ index, active = false, onSelect }: CitationChipProps) {
  return (
    <button
      type="button"
      className="citation-chip"
      aria-pressed={active}
      aria-label={`Show source ${index}`}
      onClick={(event) => {
        event.preventDefault();
        event.stopPropagation();
        onSelect(index);
      }}
      data-testid={`citation-${index}`}
    >
      [{index}]
    </button>
  );
}

export default CitationChip;
