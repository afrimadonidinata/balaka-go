import com.artivisi.accountingfinance.enums.Role;
import com.artivisi.accountingfinance.security.Permission;
import java.util.TreeSet;

// Run with the compiled reference application on the classpath.
class ExportPermissions {
    public static void main(String[] args) {
        System.out.println("// Code generated from Java Permission at f06fd53. DO NOT EDIT.\npackage security\n\nvar grants = map[string][]string{");
        for (Role role : Role.values()) {
            System.out.println("\"" + role.name() + "\": {");
            for (String permission : new TreeSet<>(Permission.getPermissionsForRole(role))) {
                System.out.println("\"" + permission + "\",");
            }
            System.out.println("},");
        }
        System.out.println("}");
    }
}
