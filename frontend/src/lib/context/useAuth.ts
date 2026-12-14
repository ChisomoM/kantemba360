import { useContext } from "react";
import { AuthContext, type AuthContextValue } from "./AuthContext";

/** const { user, isAuthenticated, login, logout } = useAuth(); */
export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext);
  if (context === undefined) {
    throw new Error("useAuth must be used within an AuthProvider");
  }
  return context;
}
