import type { Food, NutrientKey, SelectedFood } from "../types/food.types";

export const nutrientRows: [NutrientKey, string, string][] = [
  ["energy", "Calories", "kcal"],
  ["water", "Water", "g"],
  ["protein", "Protein", "g"],
  ["fat", "Total fat", "g"],
  ["carbs", "Carbohydrate", "g"],
  ["fiber", "Fiber", "g"],
  ["ash", "Ash", "g"],
  ["calcium", "Calcium", "mg"],
  ["phosphorus", "Phosphorus", "mg"],
  ["iron", "Iron", "mg"],
  ["sodium", "Sodium", "mg"],
  ["potassium", "Potassium", "mg"],
  ["copper", "Copper", "mg"],
  ["zinc", "Zinc", "mg"],
  ["retinol", "Retinol", "µg"],
  ["betaCarotene", "Beta carotene", "µg"],
  ["totalCarotene", "Total carotene", "µg"],
  ["thiamin", "Thiamin", "mg"],
  ["riboflavin", "Riboflavin", "mg"],
  ["niacin", "Niacin", "mg"],
  ["vitaminC", "Vitamin C", "mg"],
];

export type NutrientTotal = {
  value: number | null;
  complete: boolean;
  missingCount: number;
};

/**
 * Scales a per-100g edible-portion nutrient value by edible weight in grams.
 * BDD is informational only and is NOT multiplied here.
 * Preserves null (unknown/missing) distinct from 0.
 */
export function scaleNutrient(
  per100g: number | null | undefined,
  weight: number | "",
): number | null {
  if (
    per100g === null ||
    per100g === undefined ||
    !Number.isFinite(per100g) ||
    per100g < 0
  ) {
    return null;
  }
  const rawGrams = Number(weight);
  const grams = Number.isFinite(rawGrams) && rawGrams > 0 ? rawGrams : 0;
  return (per100g * grams) / 100;
}

/**
 * Computes totals across all 21 nutrients for selected foods.
 * If any selected food has a null value for a nutrient, that nutrient total is
 * marked incomplete (complete: false, value: null) so partial sums are not
 * displayed as full totals.
 */
export function calculateNutrientTotals(
  selected: SelectedFood[],
): Record<NutrientKey, NutrientTotal> {
  const result = {} as Record<NutrientKey, NutrientTotal>;

  for (const [key] of nutrientRows) {
    if (selected.length === 0) {
      result[key] = { value: 0, complete: true, missingCount: 0 };
      continue;
    }

    let missingCount = 0;
    let sum = 0;
    for (const food of selected) {
      const scaled = scaleNutrient(food[key], food.weight);
      if (scaled === null) {
        missingCount += 1;
      } else {
        sum += scaled;
      }
    }

    result[key] =
      missingCount > 0
        ? { value: null, complete: false, missingCount }
        : { value: sum, complete: true, missingCount: 0 };
  }

  return result;
}

/**
 * Matches catalog foods by TKPI code, name, or category.
 */
export function filterCatalogFoods(
  foods: Food[],
  query: string,
  category = "",
): Food[] {
  const q = query.trim().toLowerCase();
  const cat = category.trim();

  return foods.filter((food) => {
    if (cat && food.category !== cat) {
      return false;
    }
    if (!q) {
      return true;
    }
    return `${food.code} ${food.name} ${food.category}`
      .toLowerCase()
      .includes(q);
  });
}

export function formatBddInfo(bdd: number | null | undefined): string {
  if (bdd === null || bdd === undefined || !Number.isFinite(bdd)) {
    return "BDD —";
  }
  return `BDD ${Number.isInteger(bdd) ? bdd : bdd.toFixed(1)}%`;
}

/**
 * Builds RFC-4180 CSV for selected foods across all 21 nutrients.
 * Preserves 0 as "0" (formatted "0.00") and missing/null as empty cell "".
 */
export function buildDiaryCsv(selected: SelectedFood[]): string {
  const header = [
    "Code",
    "Food",
    "Category",
    "BDD (%)",
    "Weight (g)",
    ...nutrientRows.map(([, label, unit]) => `${label} (${unit})`),
  ];

  const rows = [
    header,
    ...selected.map((food) => [
      food.code,
      food.name,
      food.category,
      food.ediblePortionPercent === null
        ? ""
        : String(food.ediblePortionPercent),
      String(Number(food.weight) || 0),
      ...nutrientRows.map(([key]) => {
        const scaled = scaleNutrient(food[key], food.weight);
        if (scaled === null) {
          return "";
        }
        if (scaled === 0) {
          return "0";
        }
        return scaled < 0.01
          ? Number(scaled.toPrecision(2)).toString()
          : scaled.toFixed(2);
      }),
    ]),
  ];

  const escapeCsvCell = (cell: string) => {
    const safe = /^[=+\-@\t\r]/.test(cell) ? `'${cell}` : cell;
    return `"${safe.replace(/"/g, '""')}"`;
  };

  return rows.map((row) => row.map(escapeCsvCell).join(",")).join("\r\n");
}
