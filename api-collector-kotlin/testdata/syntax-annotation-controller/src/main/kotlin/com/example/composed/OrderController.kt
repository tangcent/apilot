package com.example.composed

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RestController

@RestController
class OrderController {
    @GetMapping("/orders")
    fun list(): List<String> = listOf()
}
