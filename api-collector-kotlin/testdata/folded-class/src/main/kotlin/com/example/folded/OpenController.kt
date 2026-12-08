package com.example.folded

@RestController
@RequestMapping("/open")
public open class OpenController {
    @GetMapping("/hello")
    fun hello(): Reply = Reply()
}

data class Reply(val text: String = "")
