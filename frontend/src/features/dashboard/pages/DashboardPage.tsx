import { useEffect, useState } from "react";
import { ChartColumn, PanelRightClose, Plus } from "lucide-react";
import { AppLayout } from "../../../app/layouts/AppLayout";
import { useFoodCatalog } from "../../foods/data/useFoodCatalog";
import { calculateNutrientTotals } from "../../foods/lib/calculations";
import { FoodSearch } from "../../foods/components/FoodSearch";
import { FoodTable } from "../../foods/components/FoodTable";
import { useNutrition } from "../store/useNutritionStore";
import { format } from "../../../shared/lib/formatters";

const nutrients = [
  { key: "energy", label: "Total calories", unit: "kcal" },
  { key: "protein", label: "Protein", unit: "g" },
  { key: "carbs", label: "Carbohydrates", unit: "g" },
  { key: "fat", label: "Total fat", unit: "g" },
] as const;

export default function DashboardPage() {
  const { entries, clear } = useNutrition();
  const { foodsById, loading, error, release, hydrateEntries } =
    useFoodCatalog();
  const [showAnalysis, setShowAnalysis] = useState(true);

  const entryIdsKey = entries.map((e) => e.id).join(",");

  useEffect(() => {
    if (entries.length) {
      void hydrateEntries(entries.map((e) => e.id));
    }
  }, [entryIdsKey, hydrateEntries]);

  const selected = entries.flatMap((entry) => {
    const food = foodsById[entry.id];
    return food ? [{ ...food, weight: entry.weight }] : [];
  });

  const totals = calculateNutrientTotals(selected);

  const macros = [
    {
      label: "Carbohydrates",
      total: totals.carbs,
      color: "#91b989",
    },
    {
      label: "Protein",
      total: totals.protein,
      color: "#3e8065",
    },
    {
      label: "Fat",
      total: totals.fat,
      color: "#d5bd7d",
    },
  ];

  const macroSum = macros.reduce(
    (sum, item) => sum + (item.total.value ?? 0),
    0,
  );

  function openFoodChooser() {
    const trigger = document.querySelector<HTMLButtonElement>(
      ".search-wrap .food-picker-trigger",
    );
    trigger?.focus();
    trigger?.click();
  }

  return (
    <AppLayout>
      <header className="dashboard-header">
        <div>
          <h1>Dashboard</h1>
          <p>
            {selected.length} {selected.length === 1 ? "food" : "foods"}
            {" · "}
            {totals.energy.complete && totals.energy.value !== null
              ? `${format(totals.energy.value)} kcal total`
              : "Data belum lengkap"}
            {release
              ? ` · ${release.sourceCode} (${release.versionLabel})`
              : ""}
          </p>
        </div>
        <div className="dashboard-header-actions">
          <button
            type="button"
            className="dashboard-action"
            aria-expanded={showAnalysis}
            aria-controls="breakdown"
            onClick={() => setShowAnalysis(!showAnalysis)}
          >
            <ChartColumn size={16} />
            {showAnalysis ? "Hide nutrients" : "Show nutrients"}
          </button>
          <button
            type="button"
            className="dashboard-action dashboard-action-primary"
            onClick={openFoodChooser}
          >
            <Plus size={16} /> Add food
          </button>
        </div>
      </header>

      {error && (
        <div
          role="alert"
          style={{
            marginBottom: "14px",
            padding: "10px 14px",
            borderRadius: "10px",
            background: "#fef2f2",
            border: "1px solid #fecaca",
            color: "#991b1b",
            display: "flex",
            justifyContent: "space-between",
            alignItems: "center",
            gap: "12px",
            fontSize: "14px",
          }}
        >
          <span>Gagal memuat detail bahan TKPI: {error}</span>
          <button
            type="button"
            className="dashboard-action"
            onClick={() => void hydrateEntries(entries.map((e) => e.id))}
          >
            Coba lagi
          </button>
        </div>
      )}

      {loading && entries.length > selected.length && (
        <p
          role="status"
          style={{ marginBottom: "14px", color: "#64748b", fontSize: "14px" }}
        >
          Memuat detail gizi bahan tersimpan...
        </p>
      )}

      <section className="stat-grid" aria-label="Nutrition totals">
        {nutrients.map(({ key, label, unit }) => {
          const item = totals[key];
          return (
            <article className="stat-card" key={key}>
              <div className="stat-top">
                <span>{label}</span>
              </div>
              <div className="stat-number">
                {item.complete && item.value !== null ? (
                  <>
                    {format(item.value)} <small>{unit}</small>
                  </>
                ) : (
                  <small>Data belum lengkap</small>
                )}
              </div>
            </article>
          );
        })}
      </section>

      <div
        className={`dashboard-grid${showAnalysis ? "" : " analysis-hidden"}`}
      >
        <div className="left-column">
          <section className="panel ingredients" id="ingredients">
            <div className="panel-heading">
              <div>
                <h2>Your foods</h2>
              </div>
              <div className="ingredient-actions">
                {!showAnalysis && (
                  <button
                    type="button"
                    className="analysis-icon-button"
                    aria-label="Show nutrients"
                    aria-expanded={false}
                    aria-controls="breakdown"
                    title="Show nutrients"
                    onClick={() => setShowAnalysis(true)}
                  >
                    <ChartColumn size={18} />
                  </button>
                )}
                <button
                  className="text-button"
                  onClick={clear}
                  disabled={!entries.length}
                >
                  Remove all foods
                </button>
              </div>
            </div>

            <FoodSearch />
            <FoodTable selected={selected} />

            <button className="add-another" onClick={openFoodChooser}>
              <Plus size={16} /> Add another food
            </button>
          </section>
        </div>

        <div className="right-column" hidden={!showAnalysis}>
          <section className="panel breakdown" id="breakdown">
            <div className="panel-heading">
              <div>
                <h2>Nutrition summary</h2>
              </div>
              <button
                type="button"
                className="analysis-icon-button"
                aria-label="Hide nutrients"
                aria-expanded={true}
                aria-controls="breakdown"
                title="Hide nutrients"
                onClick={() => setShowAnalysis(false)}
              >
                <PanelRightClose size={18} />
              </button>
            </div>

            <div className="energy-summary">
              <span>Total calories</span>
              <strong>
                {totals.energy.complete && totals.energy.value !== null ? (
                  <>
                    {format(totals.energy.value)} <small>kcal</small>
                  </>
                ) : (
                  <small>Data belum lengkap</small>
                )}
              </strong>
              <span>
                for {selected.length} selected{" "}
                {selected.length === 1 ? "food" : "foods"}
              </span>
            </div>

            <div className="macro-bar">
              {macros.map((item) => (
                <div
                  key={item.label}
                  style={{
                    width: `${macroSum && item.total.value ? (item.total.value / macroSum) * 100 : 0}%`,
                    background: item.color,
                  }}
                />
              ))}
            </div>

            <div className="macro-list">
              {macros.map((item) => (
                <div className="macro-row" key={item.label}>
                  <span>
                    <i style={{ background: item.color }} />
                    {item.label}
                  </span>
                  <strong>
                    {item.total.complete && item.total.value !== null ? (
                      <>
                        {format(item.total.value)} <small>g</small>
                      </>
                    ) : (
                      <small>Data belum lengkap</small>
                    )}
                  </strong>
                </div>
              ))}

              <div className="macro-row">
                <span>
                  <i />
                  Fiber
                </span>
                <strong>
                  {totals.fiber.complete && totals.fiber.value !== null ? (
                    <>
                      {format(totals.fiber.value)} <small>g</small>
                    </>
                  ) : (
                    <small>Data belum lengkap</small>
                  )}
                </strong>
              </div>
            </div>
          </section>
        </div>
      </div>
    </AppLayout>
  );
}
