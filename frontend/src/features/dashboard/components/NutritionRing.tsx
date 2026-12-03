import { useId, useState } from "react";
import { NutrientList } from "./NutrientList";
import type { NutrientAmount } from "./NutrientList";
import "./NutritionRing.css";

export type NutritionRingProps = {
  compact?: boolean;
  nutrients: NutrientAmount[];
  totals: {
    energy: number | null;
    protein: number | null;
    carbs: number | null;
    fat: number | null;
    fiber: number | null;
  };
};

const MACROS = [
  { key: "protein", label: "Protein", kcalPerGram: 4, color: "#123f9b" },
  { key: "carbs", label: "Carbohydrates", kcalPerGram: 4, color: "#0aa6d8" },
  { key: "fat", label: "Fat", kcalPerGram: 9, color: "#27c79b" },
] as const;

const RADIUS = 126;
const STROKE_WIDTH = 28;
const CIRCUMFERENCE = 2 * Math.PI * RADIUS;
const SEGMENT_GAP = 8;

const amountFormatter = new Intl.NumberFormat("en", {
  maximumFractionDigits: 1,
});
const shareFormatter = new Intl.NumberFormat("en", {
  style: "percent",
  maximumFractionDigits: 1,
});

function safeAmount(value: number | null): number {
  return value !== null && Number.isFinite(value) && value > 0 ? value : 0;
}

export function NutritionRing({
  totals,
  nutrients,
  compact = false,
}: NutritionRingProps) {
  const [view, setView] = useState<"macros" | "all">("macros");
  const chartId = useId();
  const panelId = `${chartId}-nutrients`;
  const titleId = `${chartId}-title`;
  const descriptionId = `${chartId}-description`;
  const energy =
    totals.energy === null ? null : amountFormatter.format(totals.energy);
  const fiber = safeAmount(totals.fiber);
  const macrosComplete = MACROS.every(
    (macro) =>
      totals[macro.key] !== null && Number.isFinite(totals[macro.key]),
  );
  const largestMacro = macrosComplete
    ? Math.max(...MACROS.map((macro) => safeAmount(totals[macro.key])))
    : 0;

  // Scaling first preserves energy ratios without overflowing large totals.
  const macroWeights = MACROS.map((macro) => {
    const amount = safeAmount(totals[macro.key]);
    const weight =
      macrosComplete && largestMacro > 0
        ? (amount / largestMacro) * macro.kcalPerGram
        : 0;

    return { ...macro, amount, weight };
  });
  const totalWeight = macrosComplete
    ? macroWeights.reduce((sum, macro) => sum + macro.weight, 0)
    : 0;
  const macros = macroWeights.map((macro) => ({
    ...macro,
    share: macrosComplete
      ? totalWeight > 0
        ? macro.weight / totalWeight
        : 0
      : null,
  }));
  const activeMacros = macrosComplete
    ? macros.filter((macro) => (macro.share ?? 0) > 0)
    : [];
  const hasMacroEnergy = macrosComplete && activeMacros.length > 0;
  const hasMultipleSegments = activeMacros.length > 1;

  // Reserve space for both round caps and the visible gap between segments.
  const segmentSpacing = STROKE_WIDTH + SEGMENT_GAP;
  const availableLength = hasMultipleSegments
    ? CIRCUMFERENCE - activeMacros.length * segmentSpacing
    : CIRCUMFERENCE;
  let nextOffset = hasMultipleSegments ? segmentSpacing / 2 : 0;
  const segments = activeMacros.map((macro) => {
    const length = (macro.share ?? 0) * availableLength;
    const offset = nextOffset;
    nextOffset += length + segmentSpacing;

    return { ...macro, length, offset };
  });

  const macroDescription = macros
    .map((macro) =>
      totals[macro.key] === null
        ? `${macro.label}: Data belum lengkap`
        : macro.share === null
          ? `${macro.label}: ${amountFormatter.format(macro.amount)} g`
          : `${macro.label}: ${amountFormatter.format(macro.amount)} g, ${shareFormatter.format(macro.share)} of estimated calories from protein, carbohydrates, and fat`,
    )
    .join(". ");

  const stripMacros = (["carbs", "protein"] as const).flatMap((key) =>
    macros.filter((macro) => macro.key === key),
  );

  if (compact) {
    return (
      <section
        className="nutrition-ring-summary is-compact-strip"
        aria-label="Nutrition summary"
      >
        <div className="nutrition-strip-left">
          <svg
            className="nutrition-strip-svg"
            viewBox="0 0 320 320"
            role="img"
            aria-labelledby={`${titleId} ${descriptionId}`}
          >
            <title id={titleId}>Calories by nutrient</title>
            <desc id={descriptionId}>
              Total calories:{" "}
              {energy === null ? "Data belum lengkap" : `${energy} kcal`}.{" "}
              {macroDescription}. Fiber: {amountFormatter.format(fiber)} g,
              included in carbohydrates.
              {!hasMacroEnergy &&
                " No estimated calories to show. The ring is empty."}
            </desc>

            {!hasMacroEnergy && (
              <circle
                cx="160"
                cy="160"
                r={RADIUS}
                fill="none"
                stroke="#edf0f4"
                strokeWidth={STROKE_WIDTH + 10}
              />
            )}
            {segments.map((segment) => (
              <circle
                key={segment.key}
                cx="160"
                cy="160"
                r={RADIUS}
                fill="none"
                stroke={segment.color}
                strokeWidth={STROKE_WIDTH + 10}
                strokeLinecap="round"
                strokeDasharray={
                  hasMultipleSegments
                    ? `${segment.length} ${CIRCUMFERENCE - segment.length}`
                    : undefined
                }
                strokeDashoffset={-segment.offset}
                transform="rotate(-90 160 160)"
              />
            ))}
          </svg>
          <div className="nutrition-strip-kcal">
            <strong>{energy ?? "—"}</strong>
            <span>{energy === null ? "Incomplete" : "kcal"}</span>
          </div>
        </div>

        <div className="nutrition-strip-bars" aria-hidden="true">
          {stripMacros.map((macro) => (
            <div className="nutrition-strip-bar-row" key={macro.key}>
              <div className="nutrition-strip-bar-label">
                <span>{macro.key === "carbs" ? "Carbs" : macro.label}</span>
                <b>
                  {macro.share === null
                    ? "—"
                    : shareFormatter.format(macro.share)}
                </b>
              </div>
              <div className="nutrition-strip-track">
                <div
                  className="nutrition-strip-fill"
                  style={{
                    backgroundColor: macro.color,
                    width: `${(macro.share ?? 0) * 100}%`,
                  }}
                />
              </div>
            </div>
          ))}
        </div>

        <a
          href="#/preview/breakdown"
          className="nutrition-strip-detail-btn"
          aria-label="View full nutrition breakdown"
        >
          Nutrients ▾
        </a>
      </section>
    );
  }

  return (
    <section
      className="nutrition-ring-summary"
      aria-label="Nutrition summary"
    >
      <div className="nutrition-ring-toolbar">
        <h2 className="nutrition-ring-heading">Nutrition summary</h2>
        <div
          className="nutrition-ring-toggle"
          data-view={view}
          role="group"
          aria-label="Nutrient view"
        >
          <button
            type="button"
            className="nutrition-ring-view-button"
            aria-pressed={view === "macros"}
            aria-controls={panelId}
            onClick={() => setView("macros")}
          >
            Macros
          </button>
          <button
            type="button"
            className="nutrition-ring-view-button"
            aria-pressed={view === "all"}
            aria-controls={panelId}
            onClick={() => setView("all")}
          >
            All nutrients
          </button>
        </div>
      </div>

      <div className="nutrition-ring-layout">
        <div className="nutrition-ring-chart">
          <svg
            className="nutrition-ring-svg"
            viewBox="0 0 320 320"
            role="img"
            aria-labelledby={`${titleId} ${descriptionId}`}
          >
            <title id={titleId}>Calories by nutrient</title>
            <desc id={descriptionId}>
              Total calories:{" "}
              {energy === null ? "Data belum lengkap" : `${energy} kcal`}.{" "}
              {macroDescription}. Fiber: {amountFormatter.format(fiber)} g,
              included in carbohydrates.
              {!hasMacroEnergy &&
                " No estimated calories to show. The ring is empty."}
            </desc>

            {!hasMacroEnergy && (
              <circle
                cx="160"
                cy="160"
                r={RADIUS}
                fill="none"
                stroke="#edf0f4"
                strokeWidth={STROKE_WIDTH}
              />
            )}
            {segments.map((segment) => (
              <circle
                key={segment.key}
                cx="160"
                cy="160"
                r={RADIUS}
                fill="none"
                stroke={segment.color}
                strokeWidth={STROKE_WIDTH}
                strokeLinecap="round"
                strokeDasharray={
                  hasMultipleSegments
                    ? `${segment.length} ${CIRCUMFERENCE - segment.length}`
                    : undefined
                }
                strokeDashoffset={-segment.offset}
                transform="rotate(-90 160 160)"
              />
            ))}

            <text
              className="nutrition-ring-total"
              x="160"
              y="158"
              textAnchor="middle"
              fill="#182334"
            >
              {energy ?? "—"}
            </text>
            <text
              className="nutrition-ring-unit"
              x="160"
              y="196"
              textAnchor="middle"
              fill="#626d7b"
            >
              {energy === null ? (
                <tspan fontSize="18">Data belum lengkap</tspan>
              ) : (
                "kcal"
              )}
            </text>
          </svg>
        </div>

        <div className="nutrition-ring-legend" id={panelId}>
          <h3 className="nutrition-ring-legend-heading">
            {view === "macros"
              ? "Calories by nutrient"
              : "All nutrient amounts"}
          </h3>

          {view === "all" ? (
            <NutrientList nutrients={nutrients} />
          ) : (
            <div
              className="nutrition-ring-macro-content"
              role="region"
              aria-label="Calories by nutrient"
              tabIndex={0}
            >
              <ul className="nutrition-ring-macros">
                {macros.map((macro) => (
                  <li className="nutrition-ring-macro" key={macro.key}>
                    <div className="nutrition-ring-macro-heading">
                      <span
                        className="nutrition-ring-dot"
                        style={{ backgroundColor: macro.color }}
                        aria-hidden="true"
                      />
                      <span className="nutrition-ring-label">
                        {macro.label}
                      </span>
                      <span className="nutrition-ring-amount">
                        {totals[macro.key] === null
                          ? "Data belum lengkap"
                          : `${amountFormatter.format(macro.amount)} g`}
                      </span>
                    </div>
                    <div className="nutrition-ring-share-row">
                      <div className="nutrition-ring-track" aria-hidden="true">
                        <div
                          className="nutrition-ring-progress"
                          style={{
                            backgroundColor: macro.color,
                            width: `${(macro.share ?? 0) * 100}%`,
                          }}
                        />
                      </div>
                      <span className="nutrition-ring-percentage">
                        {macro.share === null
                          ? "—"
                          : shareFormatter.format(macro.share)}
                      </span>
                    </div>
                  </li>
                ))}
              </ul>

              <div className="nutrition-ring-fiber">
                <span
                  className="nutrition-ring-fiber-line"
                  aria-hidden="true"
                />
                <span className="nutrition-ring-label">Fiber</span>
                <span className="nutrition-ring-amount">
                  {totals.fiber === null
                    ? "Data belum lengkap"
                    : `${amountFormatter.format(fiber)} g`}
                </span>
              </div>

              {!hasMacroEnergy && (
                <p className="nutrition-ring-empty">
                  {macrosComplete
                    ? "No estimated calories to show."
                    : "Persentase makro belum tersedia karena data makro belum lengkap."}
                </p>
              )}
            </div>
          )}
        </div>
      </div>

      <div className="nutrition-ring-notes">
        <p className="nutrition-ring-note" aria-hidden={view !== "macros"}>
          {compact
            ? "Estimated calorie shares. Fiber is part of carbohydrates."
            : "Percentages estimate calories from protein, carbohydrates, and fat. Fiber is part of carbohydrates."}
        </p>
        <p className="nutrition-ring-note" aria-hidden={view !== "all"}>
          {compact
            ? "Amounts use the unit shown. Ring colors show macros."
            : "Totals are unavailable if any food has a missing value. Ring colors show estimated calorie shares from macros."}
        </p>
      </div>
    </section>
  );
}
