package com.example.folded

@RestController
@RequestMapping("api/v1/filesystem", produces = [MediaType.APPLICATION_JSON_VALUE])
@PreAuthorize("hasRole('ADMIN')")
@Tag(name = Names.FILE_SYSTEM)
class FileSystemController {
  private val fs = FileSystems.getDefault()

  @PostMapping
  @Operation(
    summary = "Directory listing",
    description = "List folders and files.",
  )
  fun getDirectoryListing(
    @RequestBody(required = false) request: DirectoryRequestDto = DirectoryRequestDto(),
  ): DirectoryListingDto =
    if (request.path.isEmpty()) {
      DirectoryListingDto(directories = listOf())
    } else {
      DirectoryListingDto(parent = request.path)
    }
}
