package com.bench;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class UserController {
    public record UserPayload(int id, String username, String email, String role, boolean active) {}

    private static final UserPayload STATIC_USER = new UserPayload(
        1001,
        "alice_dev",
        "alice@example.com",
        "member",
        true
    );

    @GetMapping("/api/user")
    public UserPayload user() {
        return STATIC_USER;
    }
}
