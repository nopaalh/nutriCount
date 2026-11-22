import { useId, useRef, useState } from "react";
import { Plus, X } from "lucide-react";
import { useFoodCatalog } from "../data/useFoodCatalog";
import { filterCatalogFoods, formatBddInfo } from "../lib/calculations";
import { useNutrition } from "../../dashboard/store/useNutritionStore";
import { format } from "../../../shared/lib/formatters";
import "./FoodSearch.css";

export function FoodSearch() {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [category, setCategory] = useState("");
  const listId = useId();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const add = useNutrition((state) => state.add);
  const { foods, categories, loading, error } = useFoodCatalog();

  const matchingFoods = filterCatalogFoods(foods, query, category);

  function closeChooser() {
    setOpen(false);
    setQuery("");
    setCategory("");
    triggerRef.current?.focus();
  }

  return (
    <>
      <div className="search-wrap">
        <button
          ref={triggerRef}
          type="button"
          className="food-picker-trigger"
          aria-expanded={open}
          aria-controls={listId}
          disabled={loading && !foods.length}
          onClick={() => setOpen(true)}
          onKeyDown={(event) => {
            if (event.key === "Escape" && open) {
              closeChooser();
            }
          }}
        >
          <Plus size={18} aria-hidden="true" />
          {loading && !foods.length
            ? "Loading TKPI catalog..."
            : "Choose a food"}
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
          <span>Available foods ({matchingFoods.length})</span>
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
            type="search"
            aria-label="Search foods by name or code"
            placeholder="Search name or code (e.g. AR001)..."
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            style={{
              flex: "1 1 180px",
              padding: "6px 10px",
              borderRadius: "8px",
              border: "1px solid #d1d5db",
              fontSize: "14px",
            }}
          />
          <select
            aria-label="Filter by category"
            value={category}
            onChange={(e) => setCategory(e.target.value)}
            style={{
              flex: "0 1 160px",
              padding: "6px 10px",
              borderRadius: "8px",
              border: "1px solid #d1d5db",
              fontSize: "14px",
            }}
          >
            <option value="">All categories</option>
            {categories.map((cat) => (
              <option key={cat} value={cat}>
                {cat}
              </option>
            ))}
          </select>
        </div>
        {error && !foods.length && (
          <p
            style={{
              padding: "10px 12px",
              margin: 0,
              fontSize: "13px",
              color: "#b91c1c",
            }}
          >
            {error}
          </p>
        )}
        {!error && !matchingFoods.length && (
          <p
            style={{
              padding: "10px 12px",
              margin: 0,
              fontSize: "13px",
              color: "#64748b",
            }}
          >
            No matching foods. Try another name, TKPI code, or category.
          </p>
        )}
        {matchingFoods.map((food) => (
          <button
            type="button"
            className="result"
            key={food.id}
            aria-label={`Add ${food.name}`}
            onClick={() => {
              add(food.id);
              closeChooser();
            }}
          >
            <span className="food-name">
              <strong>
                {food.code} · {food.name}
              </strong>
              <small>
                {food.category} ·{" "}
                {food.energy === null ? "—" : `${format(food.energy)} kcal`} per
                100 g · {formatBddInfo(food.ediblePortionPercent)}
              </small>
            </span>
            <Plus size={17} aria-hidden="true" />
          </button>
        ))}
      </div>
    </>
  );
}
