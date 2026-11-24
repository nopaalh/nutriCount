export type NutrientKey =
  | "energy"
  | "water"
  | "protein"
  | "fat"
  | "carbs"
  | "fiber"
  | "ash"
  | "calcium"
  | "phosphorus"
  | "iron"
  | "sodium"
  | "potassium"
  | "copper"
  | "zinc"
  | "retinol"
  | "betaCarotene"
  | "totalCarotene"
  | "thiamin"
  | "riboflavin"
  | "niacin"
  | "vitaminC";

export type FoodSearchResult = {
  id: string;
  code: string;
  name: string;
};

export type Food = {
  id: string;
  code: string;
  name: string;
  category: string;
  foodState?: string | null;
  sourceReference?: string | null;
  ediblePortionPercent: number | null;
  emoji: string;
} & Record<NutrientKey, number | null>;

export type SelectedFood = Food & { weight: number | "" };

export type CatalogRelease = {
  id: string;
  sourceCode: string;
  versionLabel: string;
  basisAmount: number;
  basisUnit: string;
  basisDescription: string;
};
