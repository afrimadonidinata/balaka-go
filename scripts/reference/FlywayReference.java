import org.flywaydb.core.Flyway;

// Use the reference application's dependencies to create or verify a disposable fixture.
class FlywayReference {
    public static void main(String[] args) {
        var config = Flyway.configure()
            .dataSource("jdbc:postgresql://" + args[0] + "/" + args[2],
                        "postgres", System.getenv("POSTGRES_PASSWORD"))
            .locations("filesystem:src/main/resources/db/migration");
        if (args[1].equals("seed")) {
            config.target("028").load().migrate();
        } else {
            config.load().validate();
        }
    }
}
