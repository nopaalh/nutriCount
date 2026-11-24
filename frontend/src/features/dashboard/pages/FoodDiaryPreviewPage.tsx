import { useEffect, useRef, useState } from "react";

import {
  CheckCircle2,
  Download,
  Plus,
  UtensilsCrossed,
  SlidersHorizontal,
  Trash2,
} from "lucide-react";
import { AppLayout } from "../../../app/layouts/AppLayout";
import { format } from "../../../shared/lib/formatters";
import { AddFoodDialog } from "../../foods/components/AddFoodDialog";
import { FoodEntryRow } from "../../foods/components/FoodEntryRow";
import { useFoodCatalog } from "../../foods/data/useFoodCatalog";
import {
  buildDiaryCsv,
  calculateNutrientTotals,
  nutrientRows,
  scaleNutrient,
} from "../../foods/lib/calculations";
import { NutritionRing } from "../components/NutritionRing";

import { useNutrition } from "../store/useNutritionStore";
import "./FoodDiaryPreviewPage.css";

export default function FoodDiaryPreviewPage() {
  const { entries, addWithWeight, update, remove } = useNutrition();
  const { foodsById, loading, error, ensureFood, hydrateEntries } =
    useFoodCatalog();

  const entryIdsKey = entries.map((e) => e.id).join(",");

  useEffect(() => {
    if (entries.length) {
      void hydrateEntries(entries.map((e) => e.id));
    }
  }, [entryIdsKey, hydrateEntries]);

  const [selecting, setSelecting] = useState(false);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);

  const [category, setCategory] = useState("");
  const [showMobileFilters, setShowMobileFilters] = useState(false);
  const [isMobile, setIsMobile] = useState(
    () => window.matchMedia("(max-width: 760px)").matches,
  );
  const [mobileView, setMobileView] = useState("foods");
  const dialogRef = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const media = window.matchMedia("(max-width: 760px)");
    function updateViewport() {
      setIsMobile(media.matches);
    }
    updateViewport();
    media.addEventListener("change", updateViewport);
    return () => media.removeEventListener("change", updateViewport);
  }, []);

  useEffect(() => {
    function syncMobileView() {
      const hash = window.location.hash;
      setMobileView(hash.endsWith("/breakdown") ? "analysis" : "foods");
      if (hash === "#/preview/add" && !dialogRef.current?.open) {
        dialogRef.current?.showModal();
      }
    }
    syncMobileView();
    window.addEventListener("hashchange", syncMobileView);
    return () => window.removeEventListener("hashchange", syncMobileView);
  }, []);

  const selected = entries.flatMap((entry) => {
    const food = foodsById[entry.id];
    return food ? [{ ...food, weight: entry.weight }] : [];
  });
  const categories = [
    ...new Set(selected.map((food) => food.category).filter(Boolean)),
  ];
  const computedTotals = calculateNutrientTotals(selected);
  const totals = {
    energy: computedTotals.energy.value,
    protein: computedTotals.protein.value,
    carbs: computedTotals.carbs.value,
    fat: computedTotals.fat.value,
    fiber: computedTotals.fiber.value,
  };

  const nutrientAmounts = nutrientRows.map(([key, label, unit]) => ({
    key,
    label: key === "carbs" ? "Carbohydrates" : label,
    unit,
    value: computedTotals[key].complete ? computedTotals[key].value : null,
  }));

  const visibleFoods =
    isMobile && category
      ? selected.filter((food) => food.category === category)
      : selected;
  const visibleEnergyComplete = visibleFoods.every(
    (food) => food.energy !== null,
  );
  const visibleEnergy = visibleEnergyComplete
    ? visibleFoods.reduce(
        (sum, food) => sum + (scaleNutrient(food.energy, food.weight) ?? 0),
        0,
      )
    : null;
  const checkedIds = selectedIds.filter((id) =>
    entries.some((entry) => entry.id === id),
  );
  const allVisibleChecked =
    visibleFoods.length > 0 &&
    visibleFoods.every((food) => checkedIds.includes(food.id));

  function toggleSelecting() {
    setSelecting(!selecting);
    setSelectedIds([]);
  }

  function toggleSelection(id: string) {
    setSelectedIds((current) =>
      current.includes(id)
        ? current.filter((item) => item !== id)
        : [...current, id],
    );
  }

  function toggleVisibleSelection() {
    const visibleIds = visibleFoods.map((food) => food.id);
    setSelectedIds((current) =>
      allVisibleChecked
        ? current.filter((id) => !visibleIds.includes(id))
        : [...new Set([...current, ...visibleIds])],
    );
  }

  async function addFood(id: string, amount: number) {
    if (!Number.isFinite(amount) || amount <= 0 || amount > 100000) {
      return;
    }
    const food = await ensureFood(id);
    if (!food) {
      return;
    }
    addWithWeight(food.id, amount);
  }

  function exportCsv() {
    const csv = buildDiaryCsv(visibleFoods);
    const url = URL.createObjectURL(
      new Blob(["\uFEFF", csv], { type: "text/csv;charset=utf-8;" }),
    );
    const link = document.createElement("a");
    link.href = url;
    link.download = "nutricount-foods.csv";
    document.body.append(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  return (
    <AppLayout page="preview" onAddFood={() => dialogRef.current?.showModal()}>
      <div className="food-diary-preview" data-mobile-view={mobileView}>
        <div className="diary-mobile-actions">
          <button
            type="button"
            className="diary-button diary-mobile-export"
            aria-label="Download CSV"
            title="Download a comma-separated values (CSV) file."
            disabled={!visibleFoods.length}
            onClick={exportCsv}
          >
            <Download size={18} />
          </button>
          <button
            type="button"
            className="diary-button"
            aria-pressed={selecting}
            onClick={toggleSelecting}
          >
            {selecting ? "Finish selection" : "Select foods"}
          </button>
        </div>
        <header className="diary-header">
          <div>
            <h1>
              {isMobile && mobileView === "analysis"
                ? "Nutrition summary"
                : "Nutrition calculator"}
            </h1>
          </div>
        </header>

        {error && (
          <div
            role="alert"
            style={{
              marginBottom: "12px",
              padding: "10px 14px",
              borderRadius: "10px",
              background: "#fef2f2",
              border: "1px solid #fecaca",
              color: "#991b1b",
              display: "flex",
              justifyContent: "space-between",
              alignItems: "center",
              gap: "10px",
              fontSize: "14px",
            }}
          >
            <span>Gagal memuat detail bahan TKPI: {error}</span>
            <button
              type="button"
              className="diary-button"
              onClick={() => void hydrateEntries(entries.map((e) => e.id))}
            >
              Coba lagi
            </button>
          </div>
        )}

        {loading && entries.length > selected.length && (
          <p
            role="status"
            style={{ marginBottom: "12px", color: "#64748b", fontSize: "14px" }}
          >
            Memuat detail gizi bahan tersimpan...
          </p>
        )}

        <div id="/preview/breakdown" className="diary-summary-anchor">
          <NutritionRing
            totals={totals}
            nutrients={nutrientAmounts}
            compact={isMobile && mobileView === "foods"}
          />
        </div>

        <section
          className="diary-foods"
          id="/preview/ingredients"
          aria-labelledby="diary-foods-heading"
        >
          <div className="diary-toolbar" role="group" aria-label="Food actions">
            <button
              type="button"
              className="diary-button"
              aria-pressed={selecting}
              onClick={toggleSelecting}
            >
              <CheckCircle2 size={16} />{" "}
              {selecting ? "Finish selection" : "Select foods"}
            </button>
            <button
              type="button"
              className="diary-button"
              onClick={exportCsv}
              disabled={!visibleFoods.length}
            >
              <Download size={16} /> Download CSV
            </button>
            <button
              type="button"
              className="diary-button diary-button-dark"
              onClick={() => dialogRef.current?.showModal()}
            >
              <Plus size={17} /> Add food
            </button>
          </div>

          <div className="diary-mobile-tools">
            <div className="diary-mobile-controls">
              <button
                type="button"
                className="diary-mobile-chip"
                aria-expanded={showMobileFilters}
                aria-controls="diary-mobile-filters"
                onClick={() => setShowMobileFilters(!showMobileFilters)}
              >
                <SlidersHorizontal size={14} /> Filter
                {category && (
                  <span
                    className="diary-filter-dot"
                    aria-label="Active filter"
                  />
                )}
              </button>
            </div>
            {showMobileFilters && (
              <div
                className="diary-mobile-filter-panel"
                id="diary-mobile-filters"
              >
                <label>
                  Category
                  <select
                    value={category}
                    onChange={(event) => setCategory(event.target.value)}
                  >
                    <option value="">All categories</option>
                    {categories.map((item) => (
                      <option key={item} value={item}>
                        {item}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
            )}
          </div>

          {selecting && (
            <div className="diary-selection-bar">
              <label>
                <input
                  type="checkbox"
                  checked={allVisibleChecked}
                  onChange={toggleVisibleSelection}
                  disabled={!visibleFoods.length}
                />{" "}
                Select all listed foods
              </label>
              <span aria-live="polite">{checkedIds.length} selected</span>
              <button
                type="button"
                className="diary-button"
                disabled={!checkedIds.length}
                onClick={() => {
                  checkedIds.forEach(remove);
                  setSelectedIds([]);
                }}
              >
                <Trash2 size={15} /> Remove selected foods
              </button>
            </div>
          )}

          <div className="diary-list-heading">
            <h2 id="diary-foods-heading">
              Your foods <span>({visibleFoods.length})</span>
            </h2>
            <span>
              {visibleEnergy === null
                ? "Data belum lengkap"
                : `${format(visibleEnergy)} kcal`}
            </span>
          </div>

          {visibleFoods.length ? (
            <ul className="diary-list">
              {visibleFoods.map((food) => (
                <FoodEntryRow
                  key={food.id}
                  food={food}
                  onWeightChange={(value) => update(food.id, value)}
                  onRemove={() => remove(food.id)}
                  selection={
                    selecting
                      ? {
                          checked: checkedIds.includes(food.id),
                          onChange: () => toggleSelection(food.id),
                        }
                      : undefined
                  }
                />
              ))}
            </ul>
          ) : (
            <div className="diary-empty">
              <UtensilsCrossed size={26} aria-hidden="true" />
              <h3>
                {selected.length ? "No foods in this category" : "No foods yet"}
              </h3>
              <p>
                {selected.length
                  ? "Choose another category or clear the filter."
                  : "Choose a food and enter its weight to see calories and nutrients."}
              </p>
              <button
                className="diary-button"
                type="button"
                onClick={() => {
                  if (selected.length) {
                    setCategory("");
                  } else {
                    dialogRef.current?.showModal();
                  }
                }}
              >
                {selected.length ? "Clear filter" : "Add food"}
              </button>
            </div>
          )}
        </section>

        <AddFoodDialog
          ref={dialogRef}
          onAddFood={addFood}
          onClose={() => {
            if (window.location.hash === "#/preview/add") {
              window.location.hash = "#/preview";
            }
          }}
        />
      </div>
    </AppLayout>
  );
}
