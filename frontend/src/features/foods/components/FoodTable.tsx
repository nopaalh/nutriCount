import { Apple, Trash2 } from "lucide-react";
import { useFoodCatalog } from "../data/useFoodCatalog";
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
  const { entries, replace, update, remove } = useNutrition();
  const foods = useFoodCatalog((state) => state.foods);
  const totals = calculateNutrientTotals(selected);

  return (
    <>
      {selected.length ? (
        <div className="sheet-scroll">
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
                  <th scope="row" className="editable-cell">
                    <select
                      aria-label={`Replace ${food.name}`}
                      value={food.id}
                      onChange={(e) => replace(food.id, e.target.value)}
                    >
                      {foods.map((option) => (
                        <option
                          key={option.id}
                          value={option.id}
                          disabled={
                            option.id !== food.id &&
                            entries.some((entry) => entry.id === option.id)
                          }
                        >
                          {option.code} · {option.name}
                        </option>
                      ))}
                    </select>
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
                        onChange={(event) => {
                          const value = event.target.value;

                          if (/^\d*$/.test(value)) {
                            update(food.id, value === "" ? "" : Number(value));
                          }
                        }}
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
                <td>
                  {format(
                    selected.reduce(
                      (sum, food) => sum + (Number(food.weight) || 0),
                      0,
                    ),
                  )}
                </td>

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
