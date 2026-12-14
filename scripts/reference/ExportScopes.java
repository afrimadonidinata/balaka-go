import com.artivisi.accountingfinance.security.ApiScope;
class ExportScopes {
    public static void main(String[] args) {
        System.out.println("// Code generated from Java ApiScope at f06fd53. DO NOT EDIT.\npackage security\n");
        System.out.println("const AllScopes = \"" + ApiScope.allScopesJoined() + "\"");
        System.out.println("var ScopePermissions = map[string][]string{");
        for (var item : ApiScope.values()) {
            System.out.print("\"" + item.scope() + "\":{");
            item.grantingPermissions().stream().sorted().forEach(p -> System.out.print("\"" + p + "\","));
            System.out.println("},");
        }
        System.out.println("}");
    }
}
