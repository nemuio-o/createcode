export const GOAL_PLAN_DEFAULT_MAX_TURNS = "3";
export const GOAL_PLAN_MAX_TURNS = 100;

export type GoalPlanDraft = {
  goal: string;
  done: string;
  autoContinue: boolean;
  maxTurns: string;
};

export type GoalPlanError = "goal-required" | "completion-required" | "turns-range";

export type GoalPlanRequest = {
  goal: string;
  done: string;
  maxTurns: number;
};

export function emptyGoalPlan(): GoalPlanDraft {
  return { goal: "", done: "", autoContinue: false, maxTurns: GOAL_PLAN_DEFAULT_MAX_TURNS };
}

export function normalizeGoalPlan(value?: Partial<GoalPlanDraft>): GoalPlanDraft {
  return {
    goal: typeof value?.goal === "string" ? value.goal : "",
    done: typeof value?.done === "string" ? value.done : "",
    autoContinue: value?.autoContinue === true,
    maxTurns: typeof value?.maxTurns === "string" ? value.maxTurns : GOAL_PLAN_DEFAULT_MAX_TURNS,
  };
}

export function goalPlanError(plan: GoalPlanDraft): GoalPlanError | null {
  if (!plan.autoContinue) return null;
  if (!plan.goal.trim()) return "goal-required";
  if (!plan.done.trim()) return "completion-required";
  if (!/^\d+$/.test(plan.maxTurns)) return "turns-range";
  const turns = Number(plan.maxTurns);
  return Number.isInteger(turns) && turns >= 2 && turns <= GOAL_PLAN_MAX_TURNS ? null : "turns-range";
}

export function goalPlanRequest(plan: GoalPlanDraft): GoalPlanRequest {
  const error = goalPlanError(plan);
  if (error) throw new Error(`invalid bounded goal settings: ${error}`);
  return {
    goal: plan.goal.trim(),
    done: plan.autoContinue ? plan.done.trim() : "",
    maxTurns: plan.autoContinue ? Number(plan.maxTurns) : 1,
  };
}
