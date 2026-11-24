import { useEffect, useId, useRef, useState } from "react";
import { Plus, X } from "lucide-react";
import { useFoodCatalog } from "../data/useFoodCatalog";
import type { FoodSearchResult } from "../types/food.types";
import { useNutrition } from "../../dashboard/store/useNutritionStore";
import "./FoodSearch.css";

export function FoodSearch() {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<FoodSearchResult[]>([]);
  const [searching, setSearching] = useState(false);
  const [searchError, setSearchError] = useState<string | null>(null);
  const [selectingCode, setSelectingCode] = useState<string | null>(null);
  const listId = useId();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const add = useNutrition((state) => state.add);
  const searchFoods = useFoodCatalog((state) => state.searchFoods);
  const ensureFood = useFoodCatalog((state) => state.ensureFood);

  useEffect(() => {
    if (!open) {
      return;
    }
    const trimmed = query.trim();
    if (!trimmed) {
      setResults([]);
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
          setResults(items);
          setSearching(false);
        })
        .catch((err: unknown) => {
          if (
            controller.signal.aborted ||
            (err instanceof DOMException && err.name === "AbortError")
          ) {
            return;
          }
          setResults([]);
          setSearching(false);
          setSearchError(
            err instanceof Error ? err.message : "Gagal mencari bahan.",
          );
        });
    }, 200);

    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [open, query, searchFoods]);

  function openChooser() {
    setOpen(true);
    window.setTimeout(() => inputRef.current?.focus(), 0);
  }

  function closeChooser() {
    setOpen(false);
    setQuery("");
    setResults([]);
    setSearchError(null);
    triggerRef.current?.focus();
  }

  async function handleSelect(item: FoodSearchResult) {
    setSelectingCode(item.code);
    try {
      const food = await ensureFood(item.code);
      if (food) {
        add(food.id);
        closeChooser();
      } else {
        setSearchError("Detail gizi bahan tidak ditemukan.");
      }
    } finally {
      setSelectingCode(null);
    }
  }

  const trimmedQuery = query.trim();

  return (
    <>
      <div className="search-wrap">
        <button
          ref={triggerRef}
          type="button"
          className="food-picker-trigger"
          aria-expanded={open}
          aria-controls={listId}
          onClick={openChooser}
          onKeyDown={(event) => {
            if (event.key === "Escape" && open) {
              closeChooser();
            }
          }}
        >
          <Plus size={18} aria-hidden="true" />
          Choose a food
        </button>
      </div>
      <div
        className="results"
        id={listId}
        hidden={!open}
        onKeyDown={(event) => {
          if (event.key === "Escape") {
            closeChooser();
          }
        }}
      >
        <div className="results-heading">
          <span>
            {trimmedQuery
              ? `Matching foods (${results.length})`
              : "Search foods"}
          </span>
          <button
            type="button"
            onClick={closeChooser}
            aria-label="Close food chooser"
          >
            <X size={16} aria-hidden="true" />
          </button>
        </div>
        <div
          style={{
            display: "flex",
            gap: "8px",
            padding: "8px 12px",
            flexWrap: "wrap",
          }}
        >
          <input
            ref={inputRef}
            type="search"
            aria-label="Search foods by name or code"
            placeholder="Type food name or code (e.g. beras, AR001)..."
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            style={{
              flex: "1 1 220px",
              padding: "6px 10px",
              borderRadius: "8px",
              border: "1px solid #d1d5db",
              fontSize: "14px",
            }}
          />
        </div>
        {searchError && (
          <p
            role="alert"
            style={{
              padding: "10px 12px",
              margin: 0,
              fontSize: "13px",
              color: "#b91c1c",
            }}
          >
            {searchError}
          </p>
        )}
        {!searchError && !trimmedQuery && (
          <p
            style={{
              padding: "10px 12px",
              margin: 0,
              fontSize: "13px",
              color: "#64748b",
            }}
          >
            Type a food name or TKPI code to see up to 15 suggestions.
          </p>
        )}
        {!searchError && trimmedQuery && searching && (
          <p
            role="status"
            style={{
              padding: "10px 12px",
              margin: 0,
              fontSize: "13px",
              color: "#64748b",
            }}
          >
            Searching...
          </p>
        )}
        {!searchError && trimmedQuery && !searching && !results.length && (
          <p
            style={{
              padding: "10px 12px",
              margin: 0,
              fontSize: "13px",
              color: "#64748b",
            }}
          >
            No matching foods. Try another name or TKPI code.
          </p>
        )}
        {results.map((food) => (
          <button
            type="button"
            className="result"
            key={food.id}
            aria-label={`Add ${food.name}`}
            disabled={selectingCode !== null}
            onClick={() => void handleSelect(food)}
          >
            <span className="food-name">
              <strong>{food.name}</strong>
              <small>{food.code}</small>
            </span>
            <Plus size={17} aria-hidden="true" />
          </button>
        ))}
      </div>
    </>
  );
}
