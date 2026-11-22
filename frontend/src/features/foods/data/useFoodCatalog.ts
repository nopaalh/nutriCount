import { create } from "zustand";
import type { CatalogRelease, Food, NutrientKey } from "../types/food.types";

type ApiFoodItem = {
  id: string;
  code: string;
  name: string;
  category: string;
  foodState?: string | null;
  sourceReference?: string | null;
  ediblePortionPercent: number | null;
} & Record<NutrientKey, number | null>;

type ApiFoodsResponse = {
  source: string;
  release: CatalogRelease;
  foods: ApiFoodItem[];
};

const CATEGORY_EMOJI: Record<string, string> = {
  Serealia: "🍚",
  Umbi: "🥔",
  "Kacang-kacangan": "🫘",
  Sayuran: "🥬",
  "Buah-buahan": "🍌",
  "Daging & Unggas": "🍗",
  "Ikan & Seafood": "🐟",
  Telur: "🥚",
  Susu: "🥛",
  "Lemak & Minyak": "🫒",
  Gula: "🧂",
};

function emojiForCategory(category: string): string {
  return CATEGORY_EMOJI[category] ?? "🍽️";
}

type FoodCatalogStore = {
  foods: Food[];
  categories: string[];
  release: CatalogRelease | null;
  loading: boolean;
  loaded: boolean;
  error: string | null;
  load: (force?: boolean) => Promise<void>;
};

let inFlight: Promise<void> | null = null;

export const useFoodCatalog = create<FoodCatalogStore>((set, get) => ({
  foods: [],
  categories: [],
  release: null,
  loading: false,
  loaded: false,
  error: null,
  load: async (force = false) => {
    const state = get();
    if (!force && (state.loaded || state.loading)) {
      return inFlight ?? undefined;
    }

    set({ loading: true, error: null });
    inFlight = (async () => {
      try {
        const res = await fetch("/api/foods", {
          headers: { Accept: "application/json" },
        });
        if (!res.ok) {
          throw new Error(`Catalog API returned HTTP ${res.status}`);
        }
        const payload = (await res.json()) as ApiFoodsResponse;
        const foods: Food[] = (payload.foods ?? []).map((item) => ({
          ...item,
          id: item.code,
          emoji: emojiForCategory(item.category),
        }));
        const categories = [
          ...new Set(foods.map((f) => f.category).filter(Boolean)),
        ];
        set({
          foods,
          categories,
          release: payload.release ?? null,
          loading: false,
          loaded: true,
          error: null,
        });
      } catch (err) {
        set({
          loading: false,
          loaded: false,
          error:
            err instanceof Error
              ? err.message
              : "Gagal memuat katalog bahan dari API.",
        });
      } finally {
        inFlight = null;
      }
    })();

    return inFlight;
  },
}));
