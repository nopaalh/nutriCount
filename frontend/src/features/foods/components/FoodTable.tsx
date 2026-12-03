import { Fragment, useState } from "react";
import { Apple, ChevronDown, ChevronRight, Trash2 } from "lucide-react";
import {
  calculateNutrientTotals,
  nutrientRows,
  scaleNutrient,
} from "../lib/calculations";
import type { SelectedFood } from "../types/food.types";
import { useNutrition } from "../../dashboard/store/useNutritionStore";
import { format } from "../../../shared/lib/formatters";

const columnLabels: Record<string, string> = {
  energy: "Calories",
  carbs: "Carbohydrates",
};

export function FoodTable({ selected }: { selected: SelectedFood[] }) {
  const { update, remove } = useNutrition();
  const [expandedIds, setExpandedIds] = useState<Record<string, boolean>>({});
  const totals = calculateNutrientTotals(selected);
  const totalWeight = selected.reduce(
    (sum, food) => sum + (Number(food.weight) || 0),
    0,
  );

  function toggleExpanded(id: string) {
    setExpandedIds((current) => ({ ...current, [id]: !current[id] }));
  }

  function handleWeightInput(id: string, value: string) {
    if (/^\d*$/.test(value)) {
      update(id, value === "" ? "" : Number(value));
    }
  }

  return (
    <>
      {selected.length ? (
        <>
          <div className="sheet-scroll desktop-sheet-only">
            <table className="nutrition-sheet">
              <thead>
                <tr>
                  <th scope="col">Food</th>
                  <th scope="col">
                    BDD <small>%</small>
                  </th>
                  <th scope="col">
                    Weight <small>g</small>
                  </th>
                  {nutrientRows.map(([key, label, unit]) => (
                    <th scope="col" key={key}>
                      {columnLabels[key] ?? label} <small>{unit}</small>
                    </th>
                  ))}
                  <th scope="col">
                    <span className="sr-only">Remove food</span>
                  </th>
                </tr>
              </thead>

              <tbody>
                {selected.map((food) => (
                  <tr key={food.id}>
                    <th scope="row">
                      {food.code} · {food.name}
                    </th>

                    <td title="Bagian Dapat Dimakan (informasi saja, tidak dikalikan ke berat)">
                      {food.ediblePortionPercent === null
                        ? "—"
                        : `${food.ediblePortionPercent}%`}
                    </td>

                    <td className="editable-cell">
                      <label className="weight">
                        <input
                          aria-label={`Weight of ${food.name} in grams`}
                          type="text"
                          inputMode="numeric"
                          size={5}
                          pattern="[0-9]*"
                          value={food.weight}
                          onChange={(event) =>
                            handleWeightInput(food.id, event.target.value)
                          }
                        />
                        <span>g</span>
                      </label>
                    </td>

                    {nutrientRows.map(([key]) => {
                      const scaled = scaleNutrient(food[key], food.weight);
                      return (
                        <td key={key}>
                          {scaled === null ? "—" : format(scaled)}
                        </td>
                      );
                    })}

                    <td>
                      <button
                        type="button"
                        className="delete"
                        aria-label={`Remove ${food.name}`}
                        onClick={() => remove(food.id)}
                      >
                        <Trash2 size={16} />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>

              <tfoot>
                <tr>
                  <th scope="row">Total</th>
                  <td>—</td>
                  <td>{format(totalWeight)}</td>

                  {nutrientRows.map(([key]) => {
                    const total = totals[key];
                    return (
                      <td
                        key={key}
                        title={
                          total.complete
                            ? undefined
                            : `Data belum lengkap (${total.missingCount} bahan tanpa nilai)`
                        }
                      >
                        {total.complete && total.value !== null
                          ? format(total.value)
                          : "Data belum lengkap"}
                      </td>
                    );
                  })}

                  <td />
                </tr>
              </tfoot>
            </table>
          </div>

          <div className="mobile-food-sheet">
            <table className="mobile-compact-table">
              <colgroup>
                <col className="mobile-col-food" />
                <col className="mobile-col-weight" />
                <col className="mobile-col-kcal" />
                <col className="mobile-col-delete" />
              </colgroup>
              <thead>
                <tr>
                  <th scope="col">Food</th>
                  <th scope="col" className="is-center">
                    g
                  </th>
                  <th scope="col" className="is-num">
                    kcal
                  </th>
                  <th scope="col">
                    <span className="sr-only">Remove food</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {selected.map((food) => {
                  const isExpanded = Boolean(expandedIds[food.id]);
                  const calories = scaleNutrient(food.energy, food.weight);
                  const bddLabel =
                    food.ediblePortionPercent === null
                      ? "BDD —"
                      : `${food.ediblePortionPercent}% BDD`;

                  return (
                    <Fragment key={food.id}>
                      <tr>
                        <th scope="row" className="mobile-food-cell">
                          <button
                            type="button"
                            className="mobile-food-toggle"
                            aria-expanded={isExpanded}
                            aria-controls={
                              isExpanded
                                ? `mobile-nutrients-${food.id}`
                                : undefined
                            }
                            onClick={() => toggleExpanded(food.id)}
                          >
                            <span className="mobile-food-name">
                              {food.name}
                            </span>
                            <span className="mobile-food-meta">
                              {food.code} · {bddLabel}
                              {isExpanded ? (
                                <ChevronDown size={12} aria-hidden="true" />
                              ) : (
                                <ChevronRight size={12} aria-hidden="true" />
                              )}
                            </span>
                          </button>
                        </th>
                        <td className="is-center">
                          <label className="mobile-weight-box">
                            <input
                              aria-label={`Weight of ${food.name} in grams`}
                              type="text"
                              inputMode="numeric"
                              pattern="[0-9]*"
                              value={food.weight}
                              onChange={(event) =>
                                handleWeightInput(food.id, event.target.value)
                              }
                            />
                            <span aria-hidden="true">g</span>
                          </label>
                        </td>
                        <td className="is-num mobile-kcal-cell">
                          <span className="mobile-kcal-val">
                            {calories === null ? "—" : format(calories)}
                          </span>
                          <span className="mobile-kcal-unit">kcal</span>
                        </td>
                        <td className="is-center">
                          <button
                            type="button"
                            className="mobile-delete-btn"
                            aria-label={`Remove ${food.name}`}
                            onClick={() => remove(food.id)}
                          >
                            <Trash2 size={16} />
                          </button>
                        </td>
                      </tr>
                      {isExpanded && (
                        <tr
                          id={`mobile-nutrients-${food.id}`}
                          className="mobile-nutrient-detail-row"
                        >
                          <td colSpan={4}>
                            <dl className="mobile-nutrient-grid">
                              {nutrientRows.map(([key, label, unit]) => {
                                const scaled = scaleNutrient(
                                  food[key],
                                  food.weight,
                                );
                                return (
                                  <div
                                    key={key}
                                    className="mobile-nutrient-item"
                                  >
                                    <dt>{columnLabels[key] ?? label}</dt>
                                    <dd>
                                      {scaled === null
                                        ? "—"
                                        : `${format(scaled)} ${unit}`}
                                    </dd>
                                  </div>
                                );
                              })}
                            </dl>
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  );
                })}
              </tbody>
              <tfoot>
                <tr>
                  <th scope="row">Total</th>
                  <td className="is-center">{format(totalWeight)} g</td>
                  <td className="is-num">
                    {totals.energy.complete && totals.energy.value !== null
                      ? format(totals.energy.value)
                      : "—"}
                  </td>
                  <td />
                </tr>
              </tfoot>
            </table>
            <p className="mobile-table-hint">
              Tap a food name to view all 21 nutrients
            </p>
          </div>
        </>
      ) : (
        <div className="empty">
          <Apple size={24} />
          <strong>No foods added</strong>
          <span>Choose a food to add it to your list.</span>
        </div>
      )}
    </>
  );
}
