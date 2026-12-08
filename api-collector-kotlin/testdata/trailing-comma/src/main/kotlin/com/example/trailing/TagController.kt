package com.example.trailing

import jakarta.validation.Valid
import jakarta.validation.constraints.NotNull
import jakarta.validation.constraints.Pattern
import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.PostMapping
import org.springframework.web.bind.annotation.RequestBody
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RequestParam
import org.springframework.web.bind.annotation.RestController

/** Tags of the catalog. */
@RestController
@RequestMapping("/tags")
class TagController(
    private val assembler: Assembler<
        Pair<String, List<Int>>,
    >,
) : BaseController<Tag,>() {
    /** Saves the settings of each tag. */
    @PostMapping("/settings")
    fun saveSettings(
        @RequestBody settings: Map<
            @Pattern(regexp = "[a-z]+")
            String,
            @NotNull @Valid
            TagSetting,
        >,
    ) {
    }

    /** Lists the tags of a group. */
    @GetMapping
    fun list(
        @RequestParam("group") group: String,
    ): Page<Tag,> = Page(listOf<Tag,>())

    /** Counts the tags of each name. */
    @GetMapping("/counts")
    fun counts(): Map<String, List<Int,>,> = mapOf()

    /** Finds the tags a query matches. */
    @PostMapping("/search")
    fun search(@RequestBody query: TagQuery): Page<
        Tag, // the tags found
    > = Page(listOf())

    /** Groups the tags by name. */
    @GetMapping("/by-name")
    fun byName(): TagsByName = mapOf()

    /** Echoes a wrapped value. */
    @PostMapping("/echo")
    fun echo(@RequestBody body: Wrapper<Tag, /* the tag */>): Wrapper<Tag,> = body
}
