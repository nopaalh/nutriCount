import {
  forwardRef,
  useEffect,
  useId,
  useImperativeHandle,
  useRef,
  useState,
} from "react";
import type { FormEvent, KeyboardEvent, MouseEvent, PointerEvent } from "react";
import { Plus, Search } from "lucide-react";
import { useFoodCatalog } from "../data/useFoodCatalog";
import type { FoodSearchResult } from "../types/food.types";
import { FoodEntryRow } from "./FoodEntryRow";
import { WeightInput } from "./WeightInput";
import "./AddFoodDialog.css";

type AddFoodDialogProps = {
  onAddFood: (id: string, weight: number) => Promise<void> | void;
  onClose?: () => void;
};

export const AddFoodDialog = forwardRef<HTMLDialogElement, AddFoodDialogProps>(
  function AddFoodDialog({ onAddFood, onClose }, forwardedRef) {
    const dialogRef = useRef<HTMLDialogElement>(null);
    const listRef = useRef<HTMLUListElement>(null);
    const pointerStartedOutside = useRef(false);
    const inputId = useId();
    const listId = `${inputId}-foods`;
    const helpId = `${inputId}-help`;
    const searchFoods = useFoodCatalog((state) => state.searchFoods);
    const [query, setQuery] = useState("");
    const [matchingFoods, setMatchingFoods] = useState<FoodSearchResult[]>([]);
    const [searching, setSearching] = useState(false);
    const [searchError, setSearchError] = useState<string | null>(null);
    const [foodId, setFoodId] = useState("");
    const [weight, setWeight] = useState<number | "">(100);
    const [submitting, setSubmitting] = useState(false);

    useImperativeHandle(forwardedRef, () => dialogRef.current!);

    useEffect(() => {
      const trimmed = query.trim();
      if (!trimmed) {
        setMatchingFoods([]);
        setFoodId("");
        setSearching(false);
        setSearchError(null);
        return;
      }

      const controller = new AbortController();
      setSearching(true);
      setSearchError(null);

      const timer = window.setTimeout(() => {
        void searchFoods(trimmed, controller.signal)
          .then((items) => {
            if (controller.signal.aborted) {
              return;
            }
            setMatchingFoods(items);
            setFoodId((current) =>
              items.some((food) => food.id === current)
                ? current
                : (items[0]?.id ?? ""),
            );
            setSearching(false);
          })
          .catch((err: unknown) => {
            if (
              controller.signal.aborted ||
              (err instanceof DOMException && err.name === "AbortError")
            ) {
              return;
            }
            setMatchingFoods([]);
            setFoodId("");
            setSearching(false);
            setSearchError(
              err instanceof Error ? err.message : "Failed to search foods.",
            );
          });
      }, 200);

      return () => {
        window.clearTimeout(timer);
        controller.abort();
      };
    }, [query, searchFoods]);

    const canAdd =
      !submitting &&
      matchingFoods.some((food) => food.id === foodId) &&
      Number(weight) > 0 &&
      Number(weight) <= 100000;

    function focusWeight() {
      const input = dialogRef.current?.querySelector<HTMLInputElement>(
        ".add-food-weight input",
      );
      input?.focus();
      input?.select();
    }

    function handleSearchKeyDown(event: KeyboardEvent<HTMLInputElement>) {
      if (event.key === "Escape") {
        event.preventDefault();
        dialogRef.current?.close();
      } else if (event.key === "ArrowDown" || event.key === "ArrowUp") {
        event.preventDefault();
        const options = Array.from(
          listRef.current?.querySelectorAll<HTMLInputElement>(
            "input[type=radio]",
          ) ?? [],
        );
        const option =
          event.key === "ArrowUp"
            ? options[options.length - 1]
            : (options.find((input) => input.checked) ?? options[0]);
        option?.focus();
        option?.click();
      } else if (event.key === "Enter") {
        event.preventDefault();
        if (matchingFoods.length) {
          focusWeight();
        }
      }
    }

    async function handleSubmit(event: FormEvent<HTMLFormElement>) {
      event.preventDefault();
      const amount = Number(weight);
      if (!canAdd || !Number.isFinite(amount)) {
        return;
      }
      setSubmitting(true);
      try {
        await onAddFood(foodId, amount);
        dialogRef.current?.close();
      } finally {
        setSubmitting(false);
      }
    }

    function isOutsideDialog(clientX: number, clientY: number) {
      const bounds = dialogRef.current?.getBoundingClientRect();
      return Boolean(
        bounds &&
        (clientX < bounds.left ||
          clientX > bounds.right ||
          clientY < bounds.top ||
          clientY > bounds.bottom),
      );
    }

    function handlePointerDown(event: PointerEvent<HTMLDialogElement>) {
      pointerStartedOutside.current =
        event.button === 0 &&
        event.target === event.currentTarget &&
        isOutsideDialog(event.clientX, event.clientY);
    }

    function handleBackdropClick(event: MouseEvent<HTMLDialogElement>) {
      const shouldClose =
        pointerStartedOutside.current &&
        event.target === event.currentTarget &&
        isOutsideDialog(event.clientX, event.clientY);
      pointerStartedOutside.current = false;
      if (shouldClose) {
        event.currentTarget.close();
      }
    }

    function handleClose() {
      pointerStartedOutside.current = false;
      setQuery("");
      setMatchingFoods([]);
      setSearchError(null);
      setWeight(100);
      setFoodId("");
      onClose?.();
    }

    const trimmedQuery = query.trim();

    return (
      <dialog
        className="add-food-dialog"
        ref={dialogRef}
        aria-labelledby={`${inputId}-title`}
        onClose={handleClose}
        onPointerDown={handlePointerDown}
        onClick={handleBackdropClick}
        onPointerCancel={() => {
          pointerStartedOutside.current = false;
        }}
      >
        <form onSubmit={(e) => void handleSubmit(e)}>
          <h2 className="sr-only" id={`${inputId}-title`}>
            Add food
          </h2>
          <div className="add-food-search-header">
            <Search size={18} aria-hidden="true" />
            <label className="sr-only" htmlFor={inputId}>
              Search foods
            </label>
            <input
              id={inputId}
              type="search"
              autoFocus
              autoComplete="off"
              placeholder="Type food name or TKPI code (e.g. beras, AR001)"
              aria-controls={listId}
              aria-describedby={helpId}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              onKeyDown={handleSearchKeyDown}
            />
          </div>

          <fieldset
            className="add-food-choices"
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                focusWeight();
              }
            }}
          >
            <legend className="sr-only">Matching foods</legend>
            <ul className="add-food-options" id={listId} ref={listRef}>
              {matchingFoods.map((food) => (
                <FoodEntryRow
                  key={food.id}
                  mode="picker"
                  food={food}
                  selected={foodId === food.id}
                  groupName={`${inputId}-choice`}
                  onSelect={() => setFoodId(food.id)}
                />
              ))}
            </ul>
            {searchError && (
              <p className="add-food-no-results" role="alert">
                {searchError}
              </p>
            )}
            {!searchError && !trimmedQuery && (
              <p className="add-food-no-results" role="status">
                Type a food name or TKPI code to search (up to 15 suggestions).
              </p>
            )}
            {!searchError && trimmedQuery && searching && (
              <p className="add-food-no-results" role="status">
                Searching...
              </p>
            )}
            {!searchError && trimmedQuery && !searching && !matchingFoods.length && (
              <p className="add-food-no-results" role="status">
                No foods found. Try another food name or TKPI code.
              </p>
            )}
          </fieldset>

          <div className="add-food-footer">
            <label className="add-food-weight">
              Weight (g)
              <WeightInput value={weight} onChange={setWeight} required />
            </label>
            <button
              type="submit"
              className="add-food-submit"
              disabled={!canAdd}
            >
              <Plus size={17} aria-hidden="true" /> Add food
            </button>
          </div>
          <p className="add-food-note">
            Adding a food again adds to its current weight.
          </p>
          <div className="add-food-shortcuts" id={helpId}>
            <span>
              <kbd>↑</kbd> <kbd>↓</kbd> to choose
            </span>
            <span>
              <kbd>↵</kbd> to set weight
            </span>
            <button
              type="button"
              className="add-food-dismiss"
              aria-label="Close food chooser"
              onClick={() => dialogRef.current?.close()}
            >
              <kbd>Esc</kbd> to close
            </button>
          </div>
        </form>
      </dialog>
    );
  },
);
