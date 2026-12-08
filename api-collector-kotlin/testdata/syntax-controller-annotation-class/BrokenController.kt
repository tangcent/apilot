package com.example.broken

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RestController

@RestController
@RequestMapping
annotation class InternalController(
    val value: Array<String> = [],
)

@RestController
class BrokenController {
    @GetMapping("/broken")
    fun get(): String = "ok"
}
